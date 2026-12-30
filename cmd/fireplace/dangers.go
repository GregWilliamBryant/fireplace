package main

import (
	"encoding/json"

	"fireplace/internal/danger"
	"fireplace/internal/loop"
)

// dangerRecorder records the denials of one iteration of spec, placing each in
// the loop. turn is the iteration request.
func dangerRecorder(spec loop.Spec, turn string) func(danger.Danger) error {
	var request loop.Request
	_ = json.Unmarshal([]byte(turn), &request) // fp wrote it
	return func(d danger.Danger) error {
		store, err := danger.Default()
		if err != nil {
			return err
		}
		d.Spec, d.Iteration, d.Task = spec.Name, request.Iteration, spec.ActiveTask()
		return store.Record(d)
	}
}
