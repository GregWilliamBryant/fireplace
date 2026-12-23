package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"fireplace/internal/config"
	"fireplace/internal/loop"
	"fireplace/internal/policy"
	"fireplace/internal/prs"
)

func newRaiser(dir string, cfg config.Config) *prs.Raiser {
	gh := prs.GH{}
	return &prs.Raiser{
		Store:  prs.NewStore(dir),
		Host:   gh,
		Repo:   prs.Git{Dir: dir},
		Size:   cfg.PRs.Size,
		Verify: prs.MakeVerifier(dir),
		Now:    time.Now,
		Eval:   &prs.Evaluator{Config: cfg.PRs, Now: time.Now, Open: gh},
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
	res, err := newRaiser(dir, cfg).Run(ctx)
	showPRs(out, res)
	return err
}

// raiser returns the loop's hook: it evaluates the queue after each iteration
// and reports, never failing the loop.
func raiser(out io.Writer, dir string, cfg config.Config) func(context.Context) {
	r := newRaiser(dir, cfg)
	return func(ctx context.Context) {
		res, err := r.Run(ctx)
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
		return &loop.Branch{Base: w.Base, Size: w.Size, Target: s.Target, Max: s.Max, Limit: s.Limit()}
	}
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
