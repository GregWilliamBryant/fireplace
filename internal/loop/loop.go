// Package loop runs a specification as a series of agent iterations. It holds
// no delivery state: the spec workspace does, and the loop only decides whether
// to start another iteration.
package loop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// DefaultLimit is the most iterations a run makes unless told otherwise.
const DefaultLimit = 50

// Agent runs one iteration in a new session: it is given the request as the
// user's turn and returns the structured output.
type Agent interface {
	Run(ctx context.Context, turn string) (json.RawMessage, error)
}

// AgentFunc lets a function serve as an Agent.
type AgentFunc func(ctx context.Context, turn string) (json.RawMessage, error)

func (f AgentFunc) Run(ctx context.Context, turn string) (json.RawMessage, error) {
	return f(ctx, turn)
}

// Ending is why a run stopped.
type Ending string

const (
	EndComplete    Ending = "complete"
	EndLimit       Ending = "limit"
	EndDirection   Ending = "needs-direction"
	EndFailed      Ending = "failed"
	EndInterrupted Ending = "interrupted"
	EndVersion     Ending = "unsupported-version"
)

// Result describes a finished run.
type Result struct {
	Ending     Ending
	Iterations int
	Spec       string
	State      string // the spec's state when the run stopped
	Detail     string // the reason or error
}

func (r Result) String() string {
	count := fmt.Sprintf("%d iterations", r.Iterations)
	if r.Iterations == 1 {
		count = "1 iteration"
	}
	switch r.Ending {
	case EndComplete:
		return fmt.Sprintf("PASS | %s is Complete | %s", r.Spec, count)
	case EndLimit:
		return fmt.Sprintf("FAIL | iteration limit reached after %s | %s is %s", count, r.Spec, r.State)
	case EndDirection:
		return fmt.Sprintf("BLOCKED | %s needs direction after %s | %s", r.Spec, count, r.Detail)
	case EndInterrupted:
		return fmt.Sprintf("FAIL | interrupted after %s | %s is %s", count, r.Spec, r.State)
	}
	return fmt.Sprintf("FAIL | %s stopped after %s | %s", r.Spec, count, r.Detail)
}

// Engine runs the iterations of one spec.
type Engine struct {
	Spec  Spec
	Limit int
	Agent Agent
	// Started and Ended, if set, are told of each iteration.
	Started func(Request)
	Ended   func(Record)
}

// Run iterates until the spec is Complete or something stops it. The error
// reports a run that could not be carried out, such as one already under way.
func (e Engine) Run(ctx context.Context) (Result, error) {
	result := Result{Spec: e.Spec.Name}
	if e.Limit < 1 {
		return result, errors.New("the iteration limit must be at least 1")
	}
	release, err := lock(e.Spec)
	if err != nil {
		return result, err
	}
	defer release()

	if result.State, err = e.Spec.State(); err != nil {
		return result, err
	}
	var previous *Previous
	for {
		switch {
		case result.State == completeState:
			result.Ending = EndComplete
			return result, nil
		case ctx.Err() != nil:
			result.Ending = EndInterrupted
			return result, nil
		case result.Iterations >= e.Limit:
			result.Ending = EndLimit
			return result, nil
		}
		result.Iterations++
		record, stop, err := e.iterate(ctx, result.Iterations, previous)
		if err != nil {
			return result, err
		}
		state, stateErr := e.Spec.State()
		record.State = state
		if err := appendRecord(e.Spec.Root, record); err != nil {
			return result, fmt.Errorf("record iteration %d: %w", result.Iterations, err)
		}
		if e.Ended != nil {
			e.Ended(record)
		}
		if stateErr != nil {
			return result, stateErr
		}
		result.State = state
		switch {
		case stop != "":
			result.Ending, result.Detail = stop, record.Error
			return result, nil
		case record.Outcome == NeedsDirection && state != completeState:
			result.Ending, result.Detail = EndDirection, record.Reason
			return result, nil
		}
		previous = &Previous{Outcome: record.Outcome, Task: record.Task, Summary: record.Summary, Error: record.Error}
	}
}

// iterate runs one session. stop is set if the run cannot continue.
func (e Engine) iterate(ctx context.Context, n int, previous *Previous) (record Record, stop Ending, err error) {
	request := Request{
		SchemaVersion: SchemaVersion, Spec: e.Spec.Path(),
		Iteration: n, Limit: e.Limit, Previous: previous,
	}
	turn, err := json.Marshal(request)
	if err != nil {
		return record, "", err
	}
	if e.Started != nil {
		e.Started(request)
	}
	record = Record{Spec: e.Spec.Name, Iteration: n, Started: time.Now().UTC()}
	raw, runErr := e.Agent.Run(ctx, string(turn))
	record.Ended = time.Now().UTC()

	if runErr != nil {
		if ctx.Err() != nil {
			record.Outcome = Interrupted
			return record, EndInterrupted, nil
		}
		record.Outcome, record.Error = Failed, runErr.Error()
		return record, EndFailed, nil
	}
	report, decodeErr := Decode(raw)
	if decodeErr != nil {
		record.Outcome, record.Error = Unknown, decodeErr.Error()
		var version VersionError
		if errors.As(decodeErr, &version) {
			return record, EndVersion, nil
		}
		return record, "", nil
	}
	record.Outcome, record.Task, record.Markers = report.Outcome, report.Task, report.Markers
	record.Summary, record.Reason = report.Summary, report.Reason
	return record, "", nil
}
