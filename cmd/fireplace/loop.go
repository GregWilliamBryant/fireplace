package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/charmbracelet/x/term"

	"fireplace/internal/claude"
	"fireplace/internal/communication"
	"fireplace/internal/config"
	"fireplace/internal/event"
	"fireplace/internal/loop"
	"fireplace/internal/presentation"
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

// runSpec loops over the spec until it is Complete, showing where it stands and
// printing a line for each iteration and every refused tool call.
func runSpec(ctx context.Context, out io.Writer, dir, name string, limit int) error {
	spec, err := loop.Find(dir, name)
	if err != nil {
		// The message can name folders found on disk.
		return errors.New(presentation.Plain(err.Error()))
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	// The loop report replaces the configured summary schema: fp has to be able
	// to read what comes back.
	cfg.Schema = loop.Schema()
	// A loop runs on Claude's default model, whatever chat is configured to use.
	var removed bool
	if cfg.Args, removed = claude.WithoutModel(cfg.Args); removed {
		_, _ = fmt.Fprintln(out, `-spec uses Claude's default model: --model in config "args" is not passed`)
	}
	appended := communication.Protocol(communication.Unattended, true) + "\n\n" + communication.Loop(spec.Path())

	var display presentation.LoopDisplay
	line := func(format string, args ...any) { display.Print(fmt.Sprintf(format, args...)) }
	observe := func(e event.Event) {
		if denied, ok := e.(event.Denied); ok {
			line("%s", presentation.Denial(denied))
		}
	}
	var result loop.Result
	var runErr error
	err = presentation.ShowLoop(out, os.Stdin, isTerminal(out), func(shown presentation.LoopDisplay) {
		display = shown
		engine := loop.Engine{
			Spec:  spec,
			Limit: limit,
			Agent: loop.AgentFunc(func(ctx context.Context, turn string) (json.RawMessage, error) {
				return claude.Iterate(ctx, cfg, appended, dir, turn, observe)
			}),
			Started: display.Running,
			Ended: func(r loop.Record, s loop.Status) {
				line("%s", presentation.Iteration(r))
				if r.Disagreement != "" {
					line("%s", presentation.Disagreement(r))
				}
				display.Ended(s)
			},
		}
		result, runErr = engine.Run(ctx)
	})
	if err := errors.Join(runErr, err); err != nil {
		return err
	}
	if result.Ending == loop.EndComplete {
		_, _ = fmt.Fprintln(out, presentation.Plain(result.String()))
		return nil
	}
	return errors.New(presentation.Plain(result.String()))
}
