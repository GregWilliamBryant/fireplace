package prs

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

// Git runs git in the repository and returns stdout; nil Run uses the real
// binary in Dir.
type Git struct {
	Dir string
	Run func(ctx context.Context, args ...string) ([]byte, error)
}

func (g Git) run(ctx context.Context, args ...string) ([]byte, error) {
	if g.Run != nil {
		return g.Run(ctx, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = g.Dir
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("git %s: %w", args[0], err)
	}
	return out, nil
}

// Size is added plus deleted lines between from and to, ignoring paths that
// match any exclude glob. Binary files count as zero.
func (g Git) Size(ctx context.Context, from, to string, exclude []string) (int, error) {
	args := []string{"diff", "--numstat", from, to, "--", "."}
	for _, x := range exclude {
		args = append(args, ":(exclude,glob)"+x)
	}
	out, err := g.run(ctx, args...)
	if err != nil {
		return 0, err
	}
	total := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		f := strings.Fields(line)
		if len(f) < 3 {
			return 0, fmt.Errorf("git diff --numstat: unreadable line %q", line)
		}
		for _, s := range f[:2] {
			if s == "-" {
				continue
			}
			n, err := strconv.Atoi(s)
			if err != nil {
				return 0, fmt.Errorf("git diff --numstat: unreadable line %q", line)
			}
			total += n
		}
	}
	return total, nil
}

// Within reports whether size is within the limit: max plus tolerance.
func Within(size int, s config.Size) bool { return size <= s.Limit() }

// Verifier checks that `make lint build test` passes at rev, in a checkout
// that leaves the working tree alone.
type Verifier func(ctx context.Context, rev string) error

// Split is the outcome of splitting an oversized entry.
type Split struct {
	// First and Second are the two entries to queue in order. Second keeps the
	// original branch and is based on First.
	First, Second Entry
	// Sizes of each part.
	FirstSize, SecondSize int
}

// ErrNeedsModel means no commit boundary yields two functional parts; a split
// would need a model request, which the caller reports as a request.
var ErrNeedsModel = errors.New("no commit boundary splits the branch; a model request is needed")

// ErrCannotSplit means the branch cannot be split into two units that each pass
// the checks. The message says why; the entry needs the engineer.
type ErrCannotSplit struct{ Why string }

func (e ErrCannotSplit) Error() string { return "cannot split: " + e.Why }

// maxVerified bounds the verification runs spent on one split.
const maxVerified = 3

// SplitEntry splits e along commit boundaries into two pull requests. Split
// points are tried best-balanced first; each candidate part must pass verify.
// Nothing is pushed, and the original branch keeps its name and tip, so no
// pushed history is rewritten. The first part is created as branch
// <branch>-part1.
func (g Git) SplitEntry(ctx context.Context, e Entry, size config.Size, verify Verifier) (Split, error) {
	out, err := g.run(ctx, "rev-list", "--reverse", e.Base+".."+e.Branch)
	if err != nil {
		return Split{}, err
	}
	commits := strings.Fields(string(out))
	if len(commits) < 2 {
		return Split{}, ErrNeedsModel
	}
	total, err := g.Size(ctx, e.Base, e.Branch, size.Exclude)
	if err != nil {
		return Split{}, err
	}
	type cand struct {
		sha         string
		first, rest int
	}
	var cands []cand
	for _, sha := range commits[:len(commits)-1] {
		a, err := g.Size(ctx, e.Base, sha, size.Exclude)
		if err != nil {
			return Split{}, err
		}
		b, err := g.Size(ctx, sha, e.Branch, size.Exclude)
		if err != nil {
			return Split{}, err
		}
		if a == 0 || b == 0 {
			continue // one side would be empty or only excluded files
		}
		cands = append(cands, cand{sha, a, b})
	}
	if len(cands) == 0 {
		return Split{}, ErrNeedsModel
	}
	worst := func(c cand) int { return max(c.first, c.rest) }
	sort.SliceStable(cands, func(i, j int) bool { return worst(cands[i]) < worst(cands[j]) })

	tried := 0
	var lastErr error
	for _, c := range cands {
		if tried == maxVerified {
			break
		}
		tried++
		if err := verify(ctx, c.sha); err != nil {
			lastErr = fmt.Errorf("first part at %s: %w", c.sha[:min(8, len(c.sha))], err)
			continue
		}
		if err := verify(ctx, e.Branch); err != nil {
			return Split{}, ErrCannotSplit{Why: fmt.Sprintf("branch %s does not pass make lint build test: %v", e.Branch, err)}
		}
		part1 := e.Branch + "-part1"
		if _, err := g.run(ctx, "branch", "--force", part1, c.sha); err != nil {
			return Split{}, err
		}
		first, second := e, e
		first.Branch = part1
		first.Title = e.Title + " (1/2)"
		second.Base = part1
		second.Title = e.Title + " (2/2)"
		return Split{First: first, Second: second, FirstSize: c.first, SecondSize: c.rest}, nil
	}
	why := fmt.Sprintf("%d commits, total %d lines, no tried boundary passes make lint build test", len(commits), total)
	if lastErr != nil {
		why += ": " + lastErr.Error()
	}
	return Split{}, ErrCannotSplit{Why: why}
}

// Push publishes branch to origin without force.
func (g Git) Push(ctx context.Context, branch string) error {
	_, err := g.run(ctx, "push", "origin", branch)
	return err
}

// Base says where a base branch stands on origin.
type Base int

const (
	// BaseExists means origin still has the branch.
	BaseExists Base = iota
	// BaseMerged means origin no longer has the branch and the default branch
	// contains it.
	BaseMerged
	// BaseLost means origin no longer has the branch and it is not known to be
	// merged into the default branch.
	BaseLost
)

// Base reports where branch stands on origin. A branch that is gone is merged
// only if a local copy of it is contained in the default branch as origin has it.
// It returns the default branch's name as well.
func (g Git) Base(ctx context.Context, branch string) (Base, string, error) {
	def, err := g.defaultBranch(ctx)
	if err != nil {
		return BaseExists, "", err
	}
	def = strings.TrimPrefix(def, "origin/")
	if branch == def {
		return BaseExists, def, nil
	}
	out, err := g.run(ctx, "ls-remote", "--heads", "origin", branch)
	if err != nil {
		return BaseExists, def, err
	}
	if strings.TrimSpace(string(out)) != "" {
		return BaseExists, def, nil
	}
	if _, err := g.run(ctx, "fetch", "origin", def); err != nil {
		return BaseExists, def, err
	}
	for _, ref := range []string{branch, "origin/" + branch} {
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", ref); err != nil {
			continue
		}
		if _, err := g.run(ctx, "merge-base", "--is-ancestor", ref, "origin/"+def); err == nil {
			return BaseMerged, def, nil
		}
	}
	return BaseLost, def, nil
}
