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

	"github.com/GregWilliamBryant/fireplace/internal/usage"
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
	EndUsage       Ending = "usage-limit"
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
	case EndUsage:
		return fmt.Sprintf("BLOCKED | %s stopped after %s | %s", r.Spec, count, r.Detail)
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
	// Started and Ended, if set, are told of each iteration. Started is given
	// the means to ask how the iteration stands at a given time.
	Started func(watch func(now time.Time) Status)
	Ended   func(Record, Status)
	// Measure, if set, is called as each session starts. What it returns is
	// called when the session is over, however it ended, for what it used.
	Measure func(ctx context.Context) func(ctx context.Context) usage.Measurement
	// Pacer, if set, may hold back the start of each iteration. Paused is told
	// why and until when. Warned is told of a reason for not pacing.
	Pacer  *Pacer
	Paused func(message string)
	Warned func(message string)
	// Raise, if set, is called before each iteration takes on work, so queued
	// pull requests are raised as soon as the rules allow.
	Raise func(ctx context.Context)
	// Branch, if set, measures the working branch against its base. A nil
	// result means it could not be measured.
	Branch func(ctx context.Context) *Branch
	// Wrap, if set (it needs Branch), has fp deliver each branch when it is full.
	Wrap *Wrap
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

	doc, err := e.Spec.Read()
	if err != nil {
		return result, err
	}
	result.State = doc.State
	past, err := readHistory(e.Spec)
	if err != nil {
		return result, fmt.Errorf("read the iteration log: %w", err)
	}
	var last string // the task the last iteration worked on
	var previous *Previous
	var warned bool
	warn := func(err error) {
		if !warned && e.Warned != nil {
			e.Warned(err.Error())
		}
		warned = true
	}
	var anchor time.Time      // when the last iteration ended
	var hit *usage.LimitError // the limit that cut it off
	var stale int             // cuts in a row with no reset to wait for
	var branch wrapState
	for {
		var due bool
		if e.Wrap != nil && e.Branch != nil && ctx.Err() == nil {
			if result.State != completeState {
				name, err := e.Wrap.Advance(ctx)
				if err != nil {
					result.Ending, result.Detail = EndFailed, "start the next branch: "+err.Error()
					return result, nil
				}
				if name != "" {
					e.Wrap.note("started branch %s", name)
				}
			}
			if b := e.Branch(ctx); b != nil && !b.Queued && b.Size > 0 {
				due = b.Size >= b.Target || result.State == completeState
			}
		}
		if (result.State != completeState || due) && ctx.Err() == nil && result.Iterations < e.Limit {
			if err := e.ready(ctx, result.Iterations, anchor, hit, &stale, warn); errors.Is(err, errResetUnknown) || errors.Is(err, errPaidUnknown) {
				result.Ending, result.Detail = EndUsage, err.Error()
				return result, nil
			} else if err != nil {
				result.Ending = EndInterrupted
				return result, nil
			}
		}
		switch {
		case result.State == completeState && !due:
			result.Ending = EndComplete
			return result, nil
		case ctx.Err() != nil:
			result.Ending = EndInterrupted
			return result, nil
		case result.Iterations >= e.Limit:
			result.Ending = EndLimit
			if due {
				result.Detail = "the last branch was not queued"
			}
			return result, nil
		}
		kind, detail := KindWork, ""
		var fingerprint string
		if e.Wrap != nil {
			var stop string
			if kind, detail, stop = e.Wrap.plan(ctx, &branch, due); stop != "" {
				result.Ending, result.Detail = EndDirection, stop
				return result, nil
			}
			fingerprint = e.Wrap.Fingerprint(ctx)
		}
		if e.Raise != nil {
			e.Raise(ctx)
		}
		result.Iterations++
		request := Request{
			SchemaVersion: SchemaVersion, Spec: e.Spec.Path(),
			Iteration: result.Iterations, Limit: e.Limit, Previous: previous,
			Kind: kind, Detail: detail,
		}
		if e.Branch != nil {
			if b := e.Branch(ctx); b != nil {
				if kind == KindWork && e.Wrap == nil {
					b.Instruct() // with a Wrap, fp acts on the size itself
				}
				request.Branch = b
			}
		}
		// The engineer may have edited spec.md between iterations.
		if latest, err := e.Spec.Read(); err == nil {
			doc = latest
		}
		record, report, stop, err := e.iterate(ctx, request, watch(e.Spec, past, request, time.Now(), doc, last), &hit)
		if err != nil {
			return result, err
		}
		if hit == nil {
			stale = 0
		}
		after, readErr := e.Spec.Read()
		state := after.State
		record.State = state
		if readErr == nil {
			record.Worked, record.Disagreement = attribute(doc, after, report, kind)
			record.Phase = phaseOf(doc, record.Worked)
		}
		if e.Branch != nil {
			if b := e.Branch(ctx); b != nil {
				record.Size, record.Overrun = b.Size, b.Size > b.Limit
			}
		}
		record.Kind = kind
		if report != nil {
			record.Verdict = report.Verdict
		}
		var wrapStop string
		if e.Wrap != nil && stop == "" {
			changed := e.Wrap.Fingerprint(ctx) != fingerprint
			wrapStop = e.Wrap.after(ctx, &branch, e.Spec.Name, kind, report, changed)
		}
		if err := appendRecord(e.Spec.Root, record); err != nil {
			return result, fmt.Errorf("record iteration %d: %w", result.Iterations, err)
		}
		past.add(record)
		if e.Pacer != nil {
			anchor = e.Pacer.Now()
		}
		if e.Ended != nil {
			// Show a task still underway, or else the one just worked on.
			shown := after.active(record.Worked)
			if shown == "" {
				shown = record.Worked
			}
			e.Ended(record, past.status(e.Spec.Name, shown, request))
		}
		if readErr != nil {
			return result, readErr
		}
		last, result.State = record.Worked, state
		switch {
		case stop != "":
			result.Ending, result.Detail = stop, record.Error
			return result, nil
		case wrapStop != "":
			result.Ending, result.Detail = EndDirection, wrapStop
			return result, nil
		case record.Outcome == NeedsDirection && state != completeState:
			result.Ending, result.Detail = EndDirection, record.Reason
			return result, nil
		}
		previous = &Previous{Outcome: record.Outcome, Task: record.Task, Summary: record.Summary, Error: record.Error}
	}
}

// iterate runs one session. stop is set if the run cannot continue; report is
// nil unless the session returned a valid one, and hit is set to the usage limit
// that cut the session off, or to nil.
func (e Engine) iterate(ctx context.Context, request Request, watch func(time.Time) Status, hit **usage.LimitError) (record Record, report *Report, stop Ending, err error) {
	*hit = nil
	turn, err := json.Marshal(request)
	if err != nil {
		return record, nil, "", err
	}
	if e.Started != nil {
		e.Started(watch)
	}
	measured := func(context.Context) usage.Measurement { return usage.Measurement{} }
	if e.Measure != nil {
		measured = e.Measure(ctx)
	}
	record = Record{Spec: e.Spec.Name, Iteration: request.Iteration, Started: time.Now().UTC()}
	raw, runErr := e.Agent.Run(ctx, string(turn))
	record.Ended = time.Now().UTC()
	// Taken after Ended, so that reading usage is not counted as working time.
	measurement := measured(ctx)
	if e.Measure != nil {
		record.Usage = &measurement
	}

	if runErr != nil {
		if ctx.Err() != nil {
			record.Outcome = Interrupted
			return record, nil, EndInterrupted, nil
		}
		if errors.As(runErr, hit) {
			record.Outcome, record.Error = Limited, runErr.Error()
			if record.Usage == nil {
				record.Usage = &measurement
			}
			record.Usage.LimitReached = true
			return record, nil, "", nil
		}
		record.Outcome, record.Error = Failed, runErr.Error()
		return record, nil, EndFailed, nil
	}
	decoded, decodeErr := Decode(raw)
	if decodeErr != nil {
		record.Outcome, record.Error = Unknown, decodeErr.Error()
		var version VersionError
		if errors.As(decodeErr, &version) {
			return record, nil, EndVersion, nil
		}
		return record, nil, "", nil
	}
	record.Outcome, record.Task, record.Markers = decoded.Outcome, decoded.Task, decoded.Markers
	record.Summary, record.Reason = decoded.Summary, decoded.Reason
	return record, &decoded, "", nil
}
