package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"fireplace/internal/claude"
	"fireplace/internal/communication"
	"fireplace/internal/config"
	"fireplace/internal/event"
	"fireplace/internal/loop"
	"fireplace/internal/presentation"
)

// runSpec loops over the spec until it is Complete, printing a line at each
// iteration boundary and for every refused tool call.
func runSpec(ctx context.Context, out io.Writer, dir, name string, limit int) error {
	spec, err := loop.Find(dir, name)
	if err != nil {
		return err
	}
	cfg, err := config.Load(dir)
	if err != nil {
		return err
	}
	// The loop report replaces the configured summary schema: fp has to be able
	// to read what comes back.
	cfg.Schema = loop.Schema()
	appended := communication.Protocol(communication.Unattended, true) + "\n\n" + communication.Loop()

	line := func(format string, args ...any) { _, _ = fmt.Fprintf(out, format+"\n", args...) }
	observe := func(e event.Event) {
		if denied, ok := e.(event.Denied); ok {
			line("%s", presentation.Denial(denied))
		}
	}
	engine := loop.Engine{
		Spec:  spec,
		Limit: limit,
		Agent: loop.AgentFunc(func(ctx context.Context, turn string) (json.RawMessage, error) {
			return claude.Iterate(ctx, cfg, appended, dir, turn, observe)
		}),
		Started: func(r loop.Request) { line("iteration %d/%d · %s", r.Iteration, r.Limit, spec.Name) },
		Ended:   func(r loop.Record) { line("%s", presentation.Iteration(r)) },
	}
	result, err := engine.Run(ctx)
	if err != nil {
		return err
	}
	if result.Ending == loop.EndComplete {
		line("%s", presentation.Plain(result.String()))
		return nil
	}
	return errors.New(presentation.Plain(result.String()))
}
