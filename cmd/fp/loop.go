package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/GregWilliamBryant/fireplace/internal/claude"
	"github.com/GregWilliamBryant/fireplace/internal/communication"
	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/presentation"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

// isTerminal reports whether out can hold a pinned header.
func isTerminal(out io.Writer) bool {
	f, ok := out.(*os.File)
	return ok && term.IsTerminal(f.Fd()) && os.Getenv("TERM") != "dumb"
}

// listSpecs prints every spec in the folder and where it stands, in colour only
// on a terminal.
func listSpecs(out io.Writer, dir string) error {
	specs, err := loop.List(dir)
	if err != nil {
		return errors.New(presentation.Plain(err.Error()))
	}
	if len(specs) == 0 {
		_, err = fmt.Fprintln(out, "there are no specs in .local/specs")
		return err
	}
	_, err = io.WriteString(out, presentation.SpecList(specs, isTerminal(out)))
	return err
}

// browseIterations shows the recorded iterations in detail mode.
func browseIterations(in io.Reader, out io.Writer, dir string) error {
	if !isTerminal(out) {
		return errors.New("-detail needs a terminal")
	}
	records, err := loop.ReadRecords(dir)
	if err != nil {
		return errors.New(presentation.Plain(err.Error()))
	}
	return presentation.BrowseIterations(in, out, records)
}

// runSpec loops over the spec until it is Complete, showing where it stands and
// what each iteration does.
func runSpec(ctx context.Context, out io.Writer, dir, name string, limit int) error {
	spec, err := loop.Find(dir, name)
	if err != nil {
		// The message can name folders found on disk.
		return errors.New(presentation.Plain(err.Error()))
	}
	deliver, err := deliverer(out, dir, "-spec", limit)
	if err != nil {
		return err
	}
	result, err := deliver(ctx, spec)
	if err != nil {
		return err
	}
	if result.Ending == loop.EndComplete {
		_, _ = fmt.Fprintln(out, presentation.Plain(result.String()))
		return nil
	}
	return errors.New(presentation.Plain(result.String()))
}

// runAuto runs one eligible spec after another, then says how each went.
func runAuto(ctx context.Context, out io.Writer, dir string, limit int) error {
	deliver, err := deliverer(out, dir, "-auto", limit)
	if err != nil {
		return err
	}
	auto := loop.Auto{
		Root:    dir,
		Deliver: deliver,
		Changes: func(ctx context.Context) ([]string, error) { return loop.Changes(ctx, dir) },
		Chosen:  func(c loop.Choice) { _, _ = fmt.Fprintln(out, presentation.AutoChoice(c)) },
	}
	report, err := auto.Run(ctx)
	if report.Stopped != "" {
		_, _ = io.WriteString(out, presentation.AutoReport(report))
	}
	if err != nil {
		return errors.New(presentation.Plain(err.Error()))
	}
	if !report.OK {
		return errors.New("FAIL | not every eligible spec is Complete")
	}
	return nil
}

// planAuto prints the order runAuto would take, and starts nothing.
func planAuto(out io.Writer, dir string) error {
	specs, err := loop.List(dir)
	if err != nil {
		return errors.New(presentation.Plain(err.Error()))
	}
	order, skipped := loop.Plan(specs, loop.Roadmap(dir))
	_, err = io.WriteString(out, presentation.AutoPlan(order, skipped))
	return err
}

// deliverer prepares what loops over specs share, and returns the means to run
// one of them with its activity shown. flag is the one that asked for it.
func deliverer(out io.Writer, dir, flag string, limit int) (func(context.Context, loop.Spec) (loop.Result, error), error) {
	cfg, err := config.Load(dir)
	if err != nil {
		return nil, err
	}
	if err := cfg.PRs.Validate(); err != nil {
		return nil, err
	}
	// The loop report replaces the configured summary schema: fp has to be able
	// to read what comes back.
	cfg.Schema = loop.Schema()
	// A loop runs on Claude's default model, whatever chat is configured to use.
	var removed bool
	if cfg.Args, removed = claude.WithoutModel(cfg.Args); removed {
		_, _ = fmt.Fprintln(out, flag+` uses Claude's default model: --model in config "args" is not passed`)
	}

	reader := usage.NewReader(func(ctx context.Context) (usage.Reading, error) {
		return claude.ReadUsage(ctx, cfg.Path)
	}, time.Now)
	meter := claude.NewMeter(reader.Read, time.Now)

	var warned bool // a danger log that fails is reported once
	return func(ctx context.Context, spec loop.Spec) (loop.Result, error) {
		appended := communication.Protocol(communication.Unattended, true) + "\n\n" + communication.Loop(spec.Path())
		var display presentation.LoopDisplay
		observe := func(e event.Event) {
			meter.Observe(e)
			if w, ok := e.(event.Warning); ok {
				if !warned {
					display.Warned(w.Message)
				}
				warned = true
				return
			}
			display.Observe(e)
		}
		var result loop.Result
		var runErr error
		err := presentation.ShowLoop(ctx, out, os.Stdin, isTerminal(out), reader.Read, func(shown presentation.LoopDisplay) {
			display = shown
			engine := loop.Engine{
				Spec:  spec,
				Limit: limit,
				Agent: loop.AgentFunc(func(ctx context.Context, turn string) (json.RawMessage, error) {
					return claude.Iterate(ctx, cfg, appended, dir, turn, observe, dangerRecorder(spec, turn))
				}),
				Started: display.Running,
				Ended:   display.Ended,
				Measure: meter.Begin,
				Pacer:   &loop.Pacer{Read: reader.Read, Now: time.Now, Wait: loop.WaitUntil},
				Paused:  display.Paused,
				Warned:  display.Warned,
				Raise:   raiser(out, dir, cfg),
				Branch:  branchSize(dir, cfg),
				Wrap:    wrapper(out, dir, cfg, spec),
			}
			result, runErr = engine.Run(ctx)
		})
		return result, errors.Join(runErr, err)
	}, nil
}
