package loop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Auto runs one spec after another, choosing each from where the specs stand
// when the last one ends. It edits no spec.
type Auto struct {
	Root string
	// Deliver runs one spec's loop to an ending.
	Deliver func(ctx context.Context, spec Spec) (Result, error)
	// Changes lists the paths with uncommitted changes in the working tree.
	Changes func(ctx context.Context) ([]string, error)
	// Chosen, if set, is told of each spec before it is run.
	Chosen func(Choice)
}

// Attempt is one spec an Auto ran.
type Attempt struct {
	Result
	Elapsed time.Duration
}

// AutoReport is how an Auto's run went.
type AutoReport struct {
	Attempts     []Attempt
	NotAttempted []Skip   // unfinished specs that were not run
	Stopped      string   // why the run ended
	Changed      []string // uncommitted paths that stopped it
	// OK is set if every spec that was eligible at any time in the run is
	// Complete, and nothing kept the run from starting.
	OK bool
}

// failureLimit is how many specs in succession may end as Failed.
const failureLimit = 2

// Run takes eligible specs, of those that exist now, until none is left or
// something ends the run. No spec is taken twice. The error reports specs that
// could not be listed.
func (a Auto) Run(ctx context.Context) (AutoReport, error) {
	var report AutoReport
	specs, err := List(a.Root)
	if err != nil {
		return report, err
	}
	roadmap := Roadmap(a.Root)
	existing := map[string]bool{}
	for _, s := range specs {
		existing[s.Name] = true
	}
	eligible := map[string]bool{}
	note := func(specs []Listed) {
		named := byName(specs)
		for _, s := range specs {
			if existing[s.Name] && !s.Complete() && blocked(s, named) == "" {
				eligible[s.Name] = true
			}
		}
	}
	note(specs)

	taken := map[string]string{} // why a spec may not be taken again
	started := true
	if changed, err := a.Changes(ctx); err != nil {
		started, report.Stopped = false, "the working tree could not be checked: "+err.Error()
	} else if len(changed) > 0 {
		started, report.Stopped, report.Changed = false, "the working tree had uncommitted changes", changed
	}
	failures := 0
	for report.Stopped == "" {
		if ctx.Err() != nil {
			report.Stopped = "interrupted"
			break
		}
		if specs, err = List(a.Root); err != nil {
			report.Stopped = "the specs could not be listed: " + err.Error()
			break
		}
		note(specs)
		choice, ok := next(specs, roadmap, func(name string) bool { return existing[name] && taken[name] == "" })
		if !ok {
			break
		}
		if a.Chosen != nil {
			a.Chosen(choice)
		}
		taken[choice.Name] = "already attempted"
		began := time.Now()
		result, err := a.Deliver(ctx, Spec{Root: a.Root, Name: choice.Name})
		if errors.Is(err, ErrRunning) {
			taken[choice.Name] = err.Error()
			continue
		}
		result.Spec = choice.Name
		if err != nil {
			result.Ending, result.Detail = EndFailed, err.Error()
			if ctx.Err() != nil {
				result.Ending = EndInterrupted
			}
		}
		report.Attempts = append(report.Attempts, Attempt{result, time.Since(began)})

		if result.Ending == EndFailed {
			failures++
		} else {
			failures = 0
		}
		switch {
		case result.Ending == EndInterrupted:
			report.Stopped = "interrupted"
		case result.Ending == EndUsage, result.Ending == EndVersion:
			// Every other spec would meet the same thing.
			report.Stopped = fmt.Sprintf("%s ended as %s", choice.Name, result.Ending)
		case failures >= failureLimit:
			report.Stopped = fmt.Sprintf("%d specs in succession ended as %s", failures, EndFailed)
		}
		if result.Ending == EndComplete {
			continue
		}
		// An interrupted run still has to say what was left behind.
		changed, err := a.Changes(context.WithoutCancel(ctx))
		var left string
		switch {
		case err != nil:
			left = fmt.Sprintf("the working tree could not be checked after %s: %v", choice.Name, err)
		case len(changed) > 0:
			left, report.Changed = choice.Name+" left uncommitted changes", changed
		}
		if left != "" && report.Stopped != "" {
			left = report.Stopped + "; " + left
		}
		if left != "" {
			report.Stopped = left
		}
	}
	if report.Stopped == "" {
		report.Stopped = "no eligible spec remains"
	}

	if specs, err = List(a.Root); err != nil {
		return report, err
	}
	// The last completion can have made more eligible.
	note(specs)
	named := byName(specs)
	report.OK = started
	for name := range eligible {
		if !named[name].Complete() {
			report.OK = false
		}
	}
	for _, s := range specs {
		attempted := slices.ContainsFunc(report.Attempts, func(at Attempt) bool { return at.Spec == s.Name })
		if s.Complete() || attempted {
			continue
		}
		why := taken[s.Name]
		switch {
		case why != "":
		case !existing[s.Name]:
			why = "created after the run started"
		default:
			if why = blocked(s, named); why == "" {
				why = "not reached: " + report.Stopped
			}
		}
		report.NotAttempted = append(report.NotAttempted, Skip{s.Name, why})
	}
	return report, nil
}
