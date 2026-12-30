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

// Conflict is what the agent is given to resolve one reflow conflict.
type Conflict struct {
	Branch, From string
	Number       int
	// FromNumber is the pull request of From, whose discussion gives the reason
	// for the change; zero when it has none.
	FromNumber int
	// Why is the merge conflict or the failed check.
	Why string
}

// Resolver resolves a reflow conflict on one branch only: it merges From into
// Branch, fixes the result and pushes it without force. It never changes the
// checked-out branch.
type Resolver interface {
	Resolve(ctx context.Context, c Conflict) error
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
func (f *File) Reflow(ctx context.Context, remote map[string]Remote, m Merger, verify Verifier, def string, now time.Time, res Resolver, maxResolve, rework int) []Reflowed {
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
		if why := f.heldForRework(ctx, m, e, from, remote, rework); why != "" {
			e.State, e.Reason = StateNeedsEngineer, why
			blocked[e.Branch] = true
			out = append(out, Reflowed{Branch: e.Branch, From: from, Why: why})
			continue
		}
		got, err := m.MergeInto(ctx, e.Branch, from, verify)
		var c ErrConflict
		// An agent works on the one conflicting branch, then the merge is tried
		// again, so the result is verified as any other.
		for res != nil && errors.As(err, &c) && e.Resolves < maxResolve {
			e.Resolves++
			below := 0
			if i := f.Find(from); i >= 0 {
				below = f.Entries[i].Number
			}
			if rerr := res.Resolve(ctx, Conflict{Branch: e.Branch, From: from, Number: e.Number, FromNumber: below, Why: c.Why}); rerr != nil {
				c = ErrConflict{Why: c.Why + "; agent: " + short(rerr)}
				err = c
				continue
			}
			got, err = m.MergeInto(ctx, e.Branch, from, verify)
			if err == nil {
				e.Reflows = append(e.Reflows, Change{Kind: "resolved " + from, At: now})
			}
		}
		switch {
		case errors.As(err, &c):
			e.State, e.Reason = StateConflict, c.Why
			if res != nil && e.Resolves >= maxResolve {
				e.State = StateNeedsEngineer
				e.Reason = fmt.Sprintf("conflict unresolved after %d agent attempts: %s", e.Resolves, c.Why)
			}
			blocked[e.Branch] = true
			out = append(out, Reflowed{Branch: e.Branch, From: from, Why: c.Why})
		case err != nil:
			// Transient: try again at the next evaluation.
			blocked[e.Branch] = true
		case got == MergeClean:
			e.Base, e.Resolves, e.Answered = from, 0, false
			e.Reflows = append(e.Reflows, Change{Kind: "merged " + from, At: now})
			out = append(out, Reflowed{Branch: e.Branch, From: from, Clean: true})
		default:
			e.Base, e.Resolves, e.Answered = from, 0, false
		}
	}
	return out
}

// Measurer sizes the change a merge would bring into a branch.
type Measurer interface {
	// Rework is the added plus deleted lines origin/from holds that
	// origin/branch lacks.
	Rework(ctx context.Context, branch, from string) (int, error)
}

// Rework implements Measurer from the changes since the two branches diverged.
func (g Git) Rework(ctx context.Context, branch, from string) (int, error) {
	if _, err := g.run(ctx, "fetch", "origin", branch, from); err != nil {
		return 0, err
	}
	out, err := g.run(ctx, "merge-base", "origin/"+branch, "origin/"+from)
	if err != nil {
		return 0, err
	}
	return g.Size(ctx, strings.TrimSpace(string(out)), "origin/"+from, nil)
}

// Supported reports whether the change a pull request made is supported, and
// by what. A change supports the spec's direction when it answers a review
// that requested changes: the push followed the request. A comment supports it
// when one was added after the last push. Both come from recorded changes, so
// no model is asked.
func (e Entry) Supported() (string, bool) {
	var pushed, requested, commented time.Time
	for _, c := range e.Changes {
		switch c.Kind {
		case ChangePushed:
			pushed = c.At
		case ChangeRequested:
			requested = c.At
		case ChangeComment:
			commented = c.At
		}
	}
	switch {
	case !pushed.IsZero() && !commented.Before(pushed) && !commented.IsZero():
		return "a comment on the pull request supports the change", true
	case !pushed.IsZero() && requested.Before(pushed) && !requested.IsZero():
		return "the change answers a review that requested changes", true
	}
	return "", false
}

// heldForRework returns why entry e waits for an engineer instead of taking a
// change from a branch of the stack: the change is large, unsupported and
// nobody answered yet. Merging the default branch is never held, as a merged
// pull request was already accepted.
func (f *File) heldForRework(ctx context.Context, m Merger, e *Entry, from string, remote map[string]Remote, rework int) string {
	i := f.Find(from)
	ms, ok := m.(Measurer)
	if rework < 1 || !ok || e.Answered || i < 0 || remote[from].Merged {
		return ""
	}
	if _, ok := f.Entries[i].Supported(); ok {
		return ""
	}
	n, err := ms.Rework(ctx, e.Branch, from)
	if err != nil || n <= rework {
		return ""
	}
	return fmt.Sprintf("change in %s needs %d lines of rework, above %d, and nothing supports it", from, n, rework)
}

// LogName is the reflow log, kept beside the state file.
const LogName = "reflow.log"

// logReflows appends one line per reflow: clean, resolved by the agent, or
// stopped with the reason. A failure to write the log never stops a reflow.
func (r *Raiser) logReflows(f *File, rs []Reflowed) {
	if len(rs) == 0 {
		return
	}
	var b strings.Builder
	now := r.Now()
	for _, x := range rs {
		how := "stopped: " + x.Why
		if x.Clean {
			how = "clean"
			if i := f.Find(x.Branch); i >= 0 {
				if rf := f.Entries[i].Reflows; len(rf) >= 2 && strings.HasPrefix(rf[len(rf)-2].Kind, "resolved") && rf[len(rf)-2].At.Equal(now) {
					how = "resolved by agent"
				}
			}
		}
		fmt.Fprintf(&b, "%s %s <- %s %s\n", now.UTC().Format(time.RFC3339), x.Branch, x.From, how)
	}
	fh, err := os.OpenFile(filepath.Join(filepath.Dir(r.Store.Path), LogName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer func() { _ = fh.Close() }()
	_, _ = fh.WriteString(b.String())
}
