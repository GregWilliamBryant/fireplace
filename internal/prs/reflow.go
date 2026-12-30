package prs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// StateConflict marks an entry whose reflow merge conflicted or failed the
// project's checks; the reason says which.
const StateConflict = "conflict"

// Merged is the outcome of bringing one branch into another.
type Merged int

const (
	// MergeCurrent means the branch already contained the other.
	MergeCurrent Merged = iota
	// MergeClean means a merge commit was verified and pushed.
	MergeClean
)

// ErrConflict reports a merge that conflicted or failed the checks.
type ErrConflict struct{ Why string }

func (e ErrConflict) Error() string { return e.Why }

// Merger brings one branch into another as origin has them.
type Merger interface {
	// Default names the default branch.
	Default(ctx context.Context) (string, error)
	// MergeInto merges origin/from into origin/branch, verifies the result and
	// pushes it without force. It returns ErrConflict when the merge conflicts
	// or the checks fail, leaving origin and every branch unchanged.
	MergeInto(ctx context.Context, branch, from string, verify Verifier) (Merged, error)
}

// Default names the default branch, without the remote prefix.
func (g Git) Default(ctx context.Context) (string, error) {
	def, err := g.defaultBranch(ctx)
	return strings.TrimPrefix(def, "origin/"), err
}

// MergeInto implements Merger in a temporary detached worktree, leaving the
// working tree and the checked-out branch alone.
func (g Git) MergeInto(ctx context.Context, branch, from string, verify Verifier) (Merged, error) {
	if _, err := g.run(ctx, "fetch", "origin", branch, from); err != nil {
		return MergeCurrent, err
	}
	below, tip := "origin/"+from, "origin/"+branch
	if _, err := g.run(ctx, "merge-base", "--is-ancestor", below, tip); err == nil {
		return MergeCurrent, nil
	}
	scratch := filepath.Join(g.Dir, ".local", "tmp")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return MergeCurrent, err
	}
	wt, err := os.MkdirTemp(scratch, "reflow-")
	if err != nil {
		return MergeCurrent, err
	}
	if _, err := g.run(ctx, "worktree", "add", "--detach", wt, tip); err != nil {
		_ = os.RemoveAll(wt)
		return MergeCurrent, err
	}
	defer func() {
		_, _ = g.run(context.WithoutCancel(ctx), "worktree", "remove", "--force", wt)
		_ = os.RemoveAll(wt)
	}()
	w := Git{Dir: wt, Run: g.Run}
	msg := fmt.Sprintf("Merge %s into %s", from, branch)
	if _, err := w.run(ctx, "merge", "--no-edit", "-m", msg, below); err != nil {
		_, _ = w.run(context.WithoutCancel(ctx), "merge", "--abort")
		return MergeCurrent, ErrConflict{Why: fmt.Sprintf("merging %s into %s conflicts: %s", from, branch, short(err))}
	}
	out, err := w.run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return MergeCurrent, err
	}
	sha := strings.TrimSpace(string(out))
	if verify != nil {
		if err := verify(ctx, sha); err != nil {
			return MergeCurrent, ErrConflict{Why: fmt.Sprintf("checks fail after merging %s into %s: %s", from, branch, short(err))}
		}
	}
	if _, err := g.run(ctx, "push", "origin", sha+":refs/heads/"+branch); err != nil {
		return MergeCurrent, err
	}
	// The local copy only follows when it is behind; a checked-out branch is left.
	if _, err := g.run(ctx, "merge-base", "--is-ancestor", branch, sha); err == nil {
		_, _ = g.run(ctx, "branch", "-f", branch, sha)
	}
	return MergeClean, nil
}

// Reflowed is one entry brought up to date.
type Reflowed struct {
	Branch, From string
	Clean        bool
	Why          string
}

// Reflow brings each raised, unmerged entry up to date with the branch below
// it, in stack order. An entry whose base was merged moves onto the default
// branch. A conflict marks the entry and leaves everything above it alone.
// It makes no model request.
func (f *File) Reflow(ctx context.Context, remote map[string]Remote, m Merger, verify Verifier, def string, now time.Time) []Reflowed {
	var out []Reflowed
	blocked := map[string]bool{}
	for _, s := range f.Stack(remote) {
		i := f.Find(s.Branch)
		e := &f.Entries[i]
		if e.Raised.IsZero() || e.Seen.Closed || blocked[e.Base] || blocked[e.Branch] {
			blocked[e.Branch] = true
			continue
		}
		if e.State == StateConflict || e.State == StateNeedsEngineer {
			blocked[e.Branch] = true
			continue
		}
		from := e.Base
		if f.Find(from) < 0 || remote[from].Merged {
			from = def
		}
		if from == "" {
			continue
		}
		res, err := m.MergeInto(ctx, e.Branch, from, verify)
		var c ErrConflict
		switch {
		case errors.As(err, &c):
			e.State, e.Reason = StateConflict, c.Why
			blocked[e.Branch] = true
			out = append(out, Reflowed{Branch: e.Branch, From: from, Why: c.Why})
		case err != nil:
			// Transient: try again at the next evaluation.
			blocked[e.Branch] = true
		case res == MergeClean:
			e.Base = from
			e.Reflows = append(e.Reflows, Change{Kind: "merged " + from, At: now})
			out = append(out, Reflowed{Branch: e.Branch, From: from, Clean: true})
		default:
			e.Base = from
		}
	}
	return out
}
