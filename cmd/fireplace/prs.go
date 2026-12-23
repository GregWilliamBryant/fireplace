package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"fireplace/internal/config"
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
