package prs

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

// States an entry can wait in, as `fp -prs` shows them.
const (
	StateQueued        = "queued"
	StateHeld          = "held"
	StateWaitingSlot   = "waiting for slot"
	StateNeedsEngineer = "needs engineer"
	StateInReview      = "in review"
)

// Open counts the open pull requests authored by the current GitHub user.
type Open interface {
	OpenCount(ctx context.Context) (int, error)
}

// Verdict is the outcome of the rules for the queue as a whole.
type Verdict struct {
	Allowed bool
	// State and Reason describe why entries wait when not Allowed.
	State  string
	Reason string
	// Cause is set when a rule's input could not be determined; the rule is
	// then treated as not satisfied. It is non-empty only the first time a
	// given Evaluator sees that cause, so it is reported once.
	Cause string
}

// Evaluator applies the hold and open-limit rules, in that order, without any
// model request. Now is the clock; Open is only asked when needed.
type Evaluator struct {
	Config config.PRs
	Now    func() time.Time
	Open   Open
	// Raised is how many pull requests this run has raised so far. GitHub's list
	// can lag a new pull request, so the count is never below what it reported at
	// the start of the run plus Raised.
	Raised int

	start    *int
	reported string
}

// Begin starts a run: the open count is read afresh and nothing is raised yet.
func (e *Evaluator) Begin() { e.start, e.Raised = nil, 0 }

// Evaluate returns whether a pull request may be raised now. With nothing
// pending it does nothing and makes no gh request. Disabled rules are not
// evaluated.
func (e *Evaluator) Evaluate(ctx context.Context, pending int) Verdict {
	if pending == 0 {
		return Verdict{}
	}
	if h := e.Config.Hold; h != nil {
		if end, active := h.Active(e.Now()); active {
			return Verdict{State: StateHeld, Reason: "held until " + end.Format("15:04")}
		}
	}
	if limit := e.Config.MaxOpen; limit != nil {
		n, err := e.Open.OpenCount(ctx)
		if err != nil {
			return Verdict{State: StateQueued, Reason: "open pull requests unknown", Cause: e.once(err.Error())}
		}
		if e.start == nil {
			e.start = &n
		}
		n = max(n, *e.start+e.Raised)
		if n >= *limit {
			return Verdict{State: StateWaitingSlot, Reason: fmt.Sprintf("%d open pull requests, limit %d", n, *limit)}
		}
	}
	return Verdict{Allowed: true}
}

func (e *Evaluator) once(cause string) string {
	if e.reported == cause {
		return ""
	}
	e.reported = cause
	return cause
}

// GH reads open pull requests through the gh CLI. Run executes gh with the
// arguments and returns its stdout; nil uses the real binary.
type GH struct {
	Run func(ctx context.Context, args ...string) ([]byte, error)
}

// OpenCount lists the current user's open pull requests in the repository.
func (g GH) OpenCount(ctx context.Context) (int, error) {
	run := g.Run
	if run == nil {
		run = runGH
	}
	out, err := run(ctx, "pr", "list", "--author", "@me", "--state", "open", "--limit", "1000", "--json", "number")
	if err != nil {
		return 0, fmt.Errorf("gh pr list: %w", err)
	}
	var list []struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return 0, fmt.Errorf("gh pr list: unreadable output: %w", err)
	}
	return len(list), nil
}

func runGH(ctx context.Context, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, "gh", args...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, err
	}
	return out, nil
}

// Remotes lists the current user's pull requests in any state, keyed by head
// branch, so GitHub can be authoritative over the state file.
func (g GH) Remotes(ctx context.Context) (map[string]Remote, error) {
	out, err := g.run(ctx, "pr", "list", "--author", "@me", "--state", "all", "--limit", "1000", "--json", "number,headRefName,state,headRefOid,reviewDecision,comments,reviews")
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	var list []struct {
		Number int    `json:"number"`
		Head   string `json:"headRefName"`
		State  string `json:"state"`
		Oid    string `json:"headRefOid"`
		Review string `json:"reviewDecision"`
		// Only the counts are read.
		Comments []json.RawMessage `json:"comments"`
		Reviews  []json.RawMessage `json:"reviews"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("gh pr list: unreadable output: %w", err)
	}
	m := make(map[string]Remote, len(list))
	for _, p := range list {
		m[p.Head] = Remote{Number: p.Number, Open: p.State == "OPEN", Merged: p.State == "MERGED", Seen: Seen{
			Head: p.Oid, Comments: len(p.Comments), Reviews: len(p.Reviews), Changes: p.Review == "CHANGES_REQUESTED",
		}}
	}
	return m, nil
}

// Create opens the pull request for e and returns its number.
func (g GH) Create(ctx context.Context, e Entry) (int, error) {
	out, err := g.run(ctx, "pr", "create", "--base", e.Base, "--head", e.Branch, "--title", e.Title, "--body", e.Body)
	if err != nil {
		return 0, fmt.Errorf("gh pr create: %w", err)
	}
	url := strings.TrimSpace(string(out))
	n, err := strconv.Atoi(url[strings.LastIndex(url, "/")+1:])
	if err != nil {
		return 0, fmt.Errorf("gh pr create: no pull request number in %q", url)
	}
	return n, nil
}

func (g GH) run(ctx context.Context, args ...string) ([]byte, error) {
	if g.Run != nil {
		return g.Run(ctx, args...)
	}
	return runGH(ctx, args...)
}

// Discussion returns the comments and review comments of pull request n as
// text, oldest first: the reasons reviewers gave for what it changed.
func (g GH) Discussion(ctx context.Context, n int) (string, error) {
	out, err := g.run(ctx, "pr", "view", strconv.Itoa(n), "--json", "comments,reviews")
	if err != nil {
		return "", fmt.Errorf("gh pr view: %w", err)
	}
	var v struct {
		Comments []struct{ Body string }        `json:"comments"`
		Reviews  []struct{ Body, State string } `json:"reviews"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return "", fmt.Errorf("gh pr view: unreadable output: %w", err)
	}
	var b strings.Builder
	for _, c := range v.Comments {
		b.WriteString("- " + strings.TrimSpace(c.Body) + "\n")
	}
	for _, r := range v.Reviews {
		if body := strings.TrimSpace(r.Body); body != "" {
			b.WriteString("- review (" + r.State + "): " + body + "\n")
		}
	}
	return strings.TrimSpace(b.String()), nil
}
