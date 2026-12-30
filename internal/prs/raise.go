package prs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

// Host is GitHub as the raiser needs it.
type Host interface {
	Open
	Remotes(ctx context.Context) (map[string]Remote, error)
	Create(ctx context.Context, e Entry) (int, error)
}

// Repo is git as the raiser needs it.
type Repo interface {
	Size(ctx context.Context, from, to string, exclude []string) (int, error)
	SplitEntry(ctx context.Context, e Entry, size config.Size, verify Verifier) (Split, error)
	Push(ctx context.Context, branch string) error
	// Base says where a base branch stands on origin, and names the default branch.
	Base(ctx context.Context, branch string) (Base, string, error)
}

// Raiser raises queued entries when the rules allow.
type Raiser struct {
	Store  Store
	Eval   *Evaluator
	Host   Host
	Repo   Repo
	Size   config.Size
	Verify Verifier
	// Merge, when set, reflows changes through the stack at each evaluation.
	Merge Merger
	// Resolve, when set, resolves a reflow conflict, up to MaxResolve attempts.
	Resolve    Resolver
	MaxResolve int
	// Rework is the threshold of changed lines above which a change waits for
	// an engineer; zero disables the gate.
	Rework int
	Now    func() time.Time
	// Retry clears the failures of entries that gave up, so that an explicit
	// request tries them again.
	Retry bool

	reported string
}

// Result reports one evaluation.
type Result struct {
	// Raised are the entries raised, in order, with their numbers set.
	Raised []Entry
	// Split are the branches that were split.
	Split []string
	// Requests are splits that need a model request; none is made here.
	Requests []string
	// Reflowed are the merges made into raised branches.
	Reflowed []Reflowed
	// Causes are undeterminable inputs, each reported once per Raiser.
	Causes []string
}

func (r *Raiser) cause(res *Result, c string) {
	if c == "" || c == r.reported {
		return
	}
	r.reported = c
	res.Causes = append(res.Causes, c)
}

// short is an error as one line of at most 200 characters, so that the queue
// keeps why an entry could not be raised.
func short(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:199]) + "…"
	}
	return s
}

// MaxFailures is how many attempts to raise an entry may fail before it waits
// for an engineer.
const MaxFailures = 3

// failed records a failed attempt, giving up on the entry after MaxFailures so
// that it is shown first and not retried without being asked.
func (r *Raiser) failed(e *Entry, why string) {
	e.Failures++
	if e.Failures >= MaxFailures {
		wait(e, StateNeedsEngineer, fmt.Sprintf("failed %d times, last: %s", e.Failures, why))
		return
	}
	wait(e, StateQueued, why)
}

// base makes sure e's base branch still exists on origin. A base that was
// merged and deleted is replaced by the default branch. It reports whether e
// may go on.
func (r *Raiser) base(ctx context.Context, e *Entry, res *Result) bool {
	state, def, err := r.Repo.Base(ctx, e.Base)
	switch {
	case err != nil:
		r.cause(res, err.Error())
		wait(e, StateQueued, "base unknown: "+short(err))
		return false
	case state == BaseMerged:
		e.Base = def
	case state == BaseLost:
		wait(e, StateNeedsEngineer, fmt.Sprintf("base %s is gone from origin and is not merged into %s", e.Base, def))
		return false
	}
	return true
}

func wait(e *Entry, state, reason string) { e.State, e.Reason = state, reason }

// Run evaluates the queue now, holding the state lock throughout so that each
// entry is raised at most once, and raises the oldest raisable entry while
// the rules allow, re-evaluating after each. An empty queue makes no gh
// request. It never merges and never force-pushes.
func (r *Raiser) Run(ctx context.Context) (Result, error) {
	var res Result
	err := r.Store.Update(func(f *File) error {
		if !f.Active() {
			return nil
		}
		f.Evaluated = r.Now()
		remote, err := r.Host.Remotes(ctx)
		if err != nil {
			r.cause(&res, err.Error())
			for i := range f.Entries {
				if e := &f.Entries[i]; e.Raised.IsZero() && e.State != StateNeedsEngineer {
					wait(e, StateQueued, "review state unknown")
				}
			}
			return nil
		}
		f.Reconcile(remote, r.Now())
		if r.Retry {
			f.Retry()
		}
		if r.Merge != nil {
			if def, err := r.Merge.Default(ctx); err == nil {
				res.Reflowed = f.Reflow(ctx, remote, r.Merge, r.Verify, def, r.Now(), r.Resolve, r.MaxResolve, r.Rework)
				r.logReflows(f, res.Reflowed)
			} else {
				r.cause(&res, err.Error())
			}
		}
		r.Eval.Begin()
		for r.step(ctx, f, &res) {
		}
		return nil
	})
	return res, err
}

// Recheck is how long to leave the queue unevaluated while the open pull
// request limit is reached.
const Recheck = time.Hour

// Take evaluates the queue when fp is about to take on work: always while a
// slot is free, and at the limit only if the last evaluation was Recheck or
// more ago. It runs no process and makes no request for an empty queue.
func (r *Raiser) Take(ctx context.Context) (Result, error) {
	f, err := r.Store.Load()
	if err != nil {
		return Result{}, err
	}
	if !f.Active() {
		return Result{}, nil
	}
	if limit := r.Eval.Config.MaxOpen; limit != nil && !f.Evaluated.IsZero() && r.Now().Sub(f.Evaluated) < Recheck {
		if n, err := r.Host.OpenCount(ctx); err == nil && n >= *limit {
			return Result{}, nil
		}
	}
	return r.Run(ctx)
}

// step does one evaluation and reports whether to go round again.
func (r *Raiser) step(ctx context.Context, f *File, res *Result) bool {
	pending := f.Pending()
	r.Eval.Raised = len(res.Raised)
	v := r.Eval.Evaluate(ctx, len(pending))
	r.cause(res, v.Cause)
	if !v.Allowed {
		for i := range f.Entries {
			if e := &f.Entries[i]; e.Raised.IsZero() && e.State != StateNeedsEngineer {
				wait(e, v.State, v.Reason)
			}
		}
		return false
	}
	i := r.next(f)
	if i < 0 {
		return false
	}
	e := &f.Entries[i]
	if !r.base(ctx, e, res) {
		return false
	}
	size, err := r.Repo.Size(ctx, e.Base, e.Branch, r.Size.Exclude)
	if err != nil {
		r.cause(res, err.Error())
		wait(e, StateQueued, "size unknown: "+short(err))
		return false
	}
	if !e.Split && !Within(size, r.Size) {
		return r.split(ctx, f, i, size, res)
	}
	if err := r.Repo.Push(ctx, e.Branch); err != nil {
		r.cause(res, err.Error())
		r.failed(e, "push failed: "+short(err))
		return false
	}
	n, err := r.Host.Create(ctx, *e)
	if err != nil {
		r.cause(res, err.Error())
		r.failed(e, "pull request not created: "+short(err))
		return false
	}
	e.Raised, e.Number, e.Reason, e.State, e.Failures = r.Now(), n, "", "", 0
	res.Raised = append(res.Raised, *e)
	return true
}

// next returns the oldest pending entry that may be raised now, marking those
// that wait for their base, or -1.
func (r *Raiser) next(f *File) int {
	queued := map[string]bool{}
	for _, e := range f.Pending() {
		queued[e.Branch] = true
	}
	pick := -1
	for i := range f.Entries {
		e := &f.Entries[i]
		if !e.Raised.IsZero() || e.State == StateNeedsEngineer {
			continue
		}
		if queued[e.Base] {
			wait(e, StateQueued, "waiting for base "+e.Base)
			continue
		}
		if pick < 0 {
			pick = i
		} else {
			wait(e, StateQueued, "waiting for older entry")
		}
	}
	return pick
}

func (r *Raiser) split(ctx context.Context, f *File, i, size int, res *Result) bool {
	e := &f.Entries[i]
	s, err := r.Repo.SplitEntry(ctx, *e, r.Size, r.Verify)
	var cannot ErrCannotSplit
	switch {
	case err == nil:
		first, second := s.First, s.Second
		first.Split, second.Split = true, true
		first.Queued, second.Queued = e.Queued, e.Queued
		wait(&first, StateQueued, "split from "+e.Branch)
		wait(&second, StateQueued, "split from "+e.Branch)
		out := append([]Entry{}, f.Entries[:i]...)
		out = append(out, first, second)
		f.Entries = append(out, f.Entries[i+1:]...)
		res.Split = append(res.Split, second.Branch)
		return true
	case errors.Is(err, ErrNeedsModel):
		msg := fmt.Sprintf("%d lines exceeds the limit %d; splitting needs a model request, not made", size, r.Size.Limit())
		wait(e, StateNeedsEngineer, msg)
		res.Requests = append(res.Requests, e.Branch+": "+msg)
		return true
	case errors.As(err, &cannot):
		wait(e, StateNeedsEngineer, fmt.Sprintf("%d lines exceeds the limit %d; %s", size, r.Size.Limit(), cannot.Why))
		return true
	default:
		r.cause(res, err.Error())
		wait(e, StateQueued, "split failed")
		return false
	}
}
