package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// loopEnv tells the processes of an iteration which one they belong to.
const loopEnv = "FIREPLACE_ITERATION"

// recorder writes to the shared danger log, placing each denial first.
type recorder struct{ place func(*danger.Danger) }

func (r recorder) Record(d danger.Danger) error {
	store, err := danger.Default()
	if err != nil {
		return err
	}
	r.place(&d)
	return store.Record(d)
}

func (recorder) Checked(c danger.Check) error {
	store, err := danger.Default()
	if err != nil {
		return err
	}
	return store.Checked(c)
}

// hooked records for the hook.
var hooked = recorder{place: func(d *danger.Danger) {
	if iteration, name, found := strings.Cut(os.Getenv(loopEnv), " "); found && d.Mode == "unattended" {
		spec := loop.Spec{Root: d.Project, Name: name}
		d.Spec, d.Task = name, spec.ActiveTask()
		d.Iteration, _ = strconv.Atoi(iteration)
	}
}}

// dangerRecorder records for one iteration of spec, placing each denial in the
// loop. turn is the iteration request.
func dangerRecorder(spec loop.Spec, turn string) recorder {
	var request loop.Request
	_ = json.Unmarshal([]byte(turn), &request) // fp wrote it
	// For the hook, which runs as a process of the session's own.
	_ = os.Setenv(loopEnv, fmt.Sprintf("%d %s", request.Iteration, spec.Name))
	return recorder{place: func(d *danger.Danger) {
		d.Spec, d.Iteration, d.Task = spec.Name, request.Iteration, spec.ActiveTask()
	}}
}
