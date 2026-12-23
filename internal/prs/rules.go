package prs

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"fireplace/internal/config"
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

	reported string
}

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
	if max := e.Config.MaxOpen; max != nil {
		n, err := e.Open.OpenCount(ctx)
		if err != nil {
			return Verdict{State: StateQueued, Reason: "open pull requests unknown", Cause: e.once(err.Error())}
		}
		if n >= *max {
			return Verdict{State: StateWaitingSlot, Reason: fmt.Sprintf("%d open pull requests, limit %d", n, *max)}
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
