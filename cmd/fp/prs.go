package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
	"github.com/GregWilliamBryant/fireplace/internal/prs"
)

func newRaiser(dir string, cfg config.Config) *prs.Raiser {
	gh := prs.GH{}
	return &prs.Raiser{
		Store:      prs.NewStore(dir),
		Host:       gh,
		Repo:       prs.Git{Dir: dir},
		Size:       cfg.PRs.Size,
		Verify:     prs.MakeVerifier(dir),
		Merge:      prs.Git{Dir: dir},
		Resolve:    &agentResolver{dir: dir, cfg: cfg, git: prs.Git{Dir: dir}, verify: prs.MakeVerifier(dir)},
		MaxResolve: cfg.PRs.MaxResolve,
		Rework:     cfg.PRs.Rework,
		Now:        time.Now,
		Eval:       &prs.Evaluator{Config: cfg.PRs, Now: time.Now, Open: gh},
	}
}

// raiseNow is `fp -prs -raise`.
func raiseNow(ctx context.Context, out io.Writer, dir string) error {
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if err := cfg.PRs.Validate(); err != nil {
		return err
	}
	r := newRaiser(dir, cfg)
	r.Retry = true // an explicit request tries entries that gave up again
	res, err := r.Run(ctx)
	showPRs(out, res)
	return err
}

// raiser returns the loop's hook: it evaluates the queue before work is taken
// on, as the open limit allows, and reports, never failing the loop.
func raiser(out io.Writer, dir string, cfg config.Config) func(context.Context) {
	r := newRaiser(dir, cfg)
	return func(ctx context.Context) {
		res, err := r.Take(ctx)
		showPRs(out, res)
		if err != nil {
			_, _ = fmt.Fprintln(out, "prs: "+err.Error())
		}
	}
}

// listPRs is `fp -prs`: it reads the queue and GitHub and changes neither.
func listPRs(ctx context.Context, out io.Writer, dir string) error {
	l, err := prs.List(ctx, prs.NewStore(dir), prs.GH{}, time.Now())
	if err != nil {
		return err
	}
	l.Write(out)
	return nil
}

type queueRequest struct{ Title, Body, BodyFile, Base, Branch, Spec string }

// queueBranch is `fp -prs -queue`: it records the branch in the queue and
// nothing else, so it needs neither the network nor gh.
func queueBranch(out io.Writer, dir string, q queueRequest) error {
	if q.Title == "" || q.Spec == "" {
		return errors.New("-queue needs -title and -spec")
	}
	if q.Body != "" && q.BodyFile != "" {
		return errors.New("-body and -body-file are alternatives")
	}
	if q.BodyFile != "" {
		data, err := os.ReadFile(q.BodyFile)
		if err != nil {
			return err
		}
		q.Body = string(data)
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	if err := cfg.PRs.Validate(); err != nil {
		return err
	}
	ctx := context.Background()
	store := prs.NewStore(dir)
	if q.Branch == "" || q.Base == "" {
		w, err := (prs.Git{Dir: dir}).Working(ctx, store, cfg.PRs.Size)
		if err != nil {
			return err
		}
		if q.Branch == "" {
			q.Branch = w.Branch
		}
		if q.Base == "" {
			q.Base = w.Base
		}
	}
	if q.Branch == q.Base {
		return fmt.Errorf("branch %s is its own base; queue work from a feature branch", q.Branch)
	}
	if slices.Contains(policy.ProtectedBranches, q.Branch) {
		return fmt.Errorf("branch %s is protected and cannot be queued", q.Branch)
	}
	err = store.Update(func(f *prs.File) error {
		return f.Queue(prs.Entry{Branch: q.Branch, Base: q.Base, Title: q.Title, Body: q.Body, Spec: q.Spec, Queued: time.Now(), State: prs.StateQueued, Reason: "not yet evaluated"})
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "prs: queued %s (base %s)\n", q.Branch, q.Base)
	return err
}

// branchSize measures the working branch for the iteration request and log.
func branchSize(dir string, cfg config.Config) func(context.Context) *loop.Branch {
	return func(ctx context.Context) *loop.Branch {
		w, err := (prs.Git{Dir: dir}).Working(ctx, prs.NewStore(dir), cfg.PRs.Size)
		if err != nil {
			return nil
		}
		s := cfg.PRs.Size
		return &loop.Branch{Base: w.Base, Size: w.Size, Target: s.Target, Max: s.Max, Limit: s.Limit(), Queued: w.Queued}
	}
}

// wrapper is how fp delivers a full branch during a loop: it checks it, has the
// agent review it, queues what the review finds, and starts the next branch. A
// nil result leaves all of that to the agent.
func wrapper(out io.Writer, dir string, cfg config.Config, spec loop.Spec) *loop.Wrap {
	r := cfg.PRs.Review
	if !r.Enabled {
		return nil
	}
	g := prs.Git{Dir: dir}
	store := prs.NewStore(dir)
	verify := prs.MakeVerifier(dir)
	raise := raiser(out, dir, cfg)
	return &loop.Wrap{
		Verify: func(ctx context.Context) error { return verify(ctx, "HEAD") },
		Deliver: func(ctx context.Context, h loop.Handoff) error {
			s := prs.Submission{
				Spec:  h.Spec,
				Title: h.Spec + ": " + h.Title,
				Body:  h.Summary + "\n\nQueued by fp after its checks passed and a review found the branch ready (" + string(h.Verdict) + ").",
			}
			for _, p := range h.Parts {
				s.Parts = append(s.Parts, prs.Cut{Title: h.Spec + ": " + p.Title, Through: p.Through})
			}
			if err := g.Submit(ctx, store, cfg.PRs.Size, verify, r.MaxParts, policy.ProtectedBranches, s); err != nil {
				return err
			}
			raise(ctx) // a queued branch may fill a free slot at once
			return nil
		},
		Advance: func(ctx context.Context) (string, error) {
			return g.Advance(ctx, store, cfg.PRs.Size, spec.Name)
		},
		Fingerprint: func(ctx context.Context) string {
			return g.Snapshot(ctx) + stamp(filepath.Join(dir, ".local", "specs", spec.Name)) + stamp(filepath.Join(dir, ".local", "tools", "fireplace", "prs.json"))
		},
		Noted:  func(m string) { _, _ = fmt.Fprintln(out, "prs: "+m) },
		MaxFix: r.MaxFix, MaxRework: r.MaxRework, MaxParts: r.MaxParts, Stall: r.Stall,
	}
}

// stamp names the files under path with their sizes and times, so a change to
// any of them changes the stamp. A missing path stamps as empty.
func stamp(path string) string {
	var b strings.Builder
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			fmt.Fprintf(&b, "%s %d %d\n", p, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	return b.String()
}

func showPRs(out io.Writer, res prs.Result) {
	for _, e := range res.Raised {
		_, _ = fmt.Fprintf(out, "prs: raised #%d %s\n", e.Number, e.Title)
	}
	for _, b := range res.Split {
		_, _ = fmt.Fprintf(out, "prs: split %s into two\n", b)
	}
	for _, m := range res.Requests {
		_, _ = fmt.Fprintf(out, "prs: needs a model request to split: %s\n", m)
	}
	for _, c := range res.Causes {
		_, _ = fmt.Fprintf(out, "prs: %s\n", c)
	}
}
