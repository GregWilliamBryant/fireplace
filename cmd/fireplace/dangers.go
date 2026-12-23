package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"fireplace/internal/danger"
	"fireplace/internal/loop"
)

// loopEnv tells the processes of an iteration which one they belong to.
const loopEnv = "FIREPLACE_ITERATION"

// recordHooked records a denial by the hook.
func recordHooked(d danger.Danger) error {
	store, err := danger.Default()
	if err != nil {
		return err
	}
	if iteration, name, found := strings.Cut(os.Getenv(loopEnv), " "); found && d.Mode == "unattended" {
		spec := loop.Spec{Root: d.Project, Name: name}
		d.Spec, d.Task = name, spec.ActiveTask()
		d.Iteration, _ = strconv.Atoi(iteration)
	}
	return store.Record(d)
}

// dangerRecorder records the denials of one iteration of spec, placing each in
// the loop. turn is the iteration request.
func dangerRecorder(spec loop.Spec, turn string) func(danger.Danger) error {
	var request loop.Request
	_ = json.Unmarshal([]byte(turn), &request) // fp wrote it
	// For the hook, which runs as a process of the session's own.
	_ = os.Setenv(loopEnv, fmt.Sprintf("%d %s", request.Iteration, spec.Name))
	return func(d danger.Danger) error {
		store, err := danger.Default()
		if err != nil {
			return err
		}
		d.Spec, d.Iteration, d.Task = spec.Name, request.Iteration, spec.ActiveTask()
		return store.Record(d)
	}
}
