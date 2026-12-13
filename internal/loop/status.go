package loop

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"
)

// Status is where a run stands. An iteration under way counts as an attempt on
// its task, and its time so far is included.
type Status struct {
	Spec        string
	Task        string // empty if no task is underway
	Iteration   int
	Limit       int
	Attempts    int // on Task
	TaskElapsed time.Duration
	SpecElapsed time.Duration
}

// history is what earlier iterations of one spec add up to. It is totalled from
// the iteration log, so there is no second store to keep in step with it.
type history struct {
	elapsed time.Duration
	tasks   map[string]tally
}

type tally struct {
	attempts int
	elapsed  time.Duration
}

func (h *history) add(r Record) {
	took := max(r.Ended.Sub(r.Started), 0)
	h.elapsed += took
	if r.Worked == "" {
		return
	}
	if h.tasks == nil {
		h.tasks = map[string]tally{}
	}
	t := h.tasks[r.Worked]
	t.attempts++
	t.elapsed += took
	h.tasks[r.Worked] = t
}

// readHistory totals the spec's records. A line that cannot be decoded, such as
// one cut short by a crash, is left out.
func readHistory(s Spec) (history, error) {
	var h history
	data, err := os.ReadFile(LogPath(s.Root))
	if errors.Is(err, fs.ErrNotExist) {
		return h, nil
	} else if err != nil {
		return h, err
	}
	for _, line := range bytes.Split(data, []byte("\n")) {
		var r Record
		if json.Unmarshal(line, &r) == nil && r.Spec == s.Name {
			h.add(r)
		}
	}
	return h, nil
}

// status is the recorded totals, with those of the task shown.
func (h history) status(spec, task string, request Request) Status {
	t := h.tasks[task]
	return Status{
		Spec: spec, Task: task, Iteration: request.Iteration, Limit: request.Limit,
		Attempts: t.attempts, TaskElapsed: t.elapsed, SpecElapsed: h.elapsed,
	}
}

// watch follows an iteration under way. spec.md is read again on each call, so
// that a task the session has just taken up is shown.
func watch(s Spec, h history, request Request, started time.Time, doc Document, last string) func(time.Time) Status {
	return func(now time.Time) Status {
		if latest, err := s.Read(); err == nil {
			doc = latest
		}
		status := h.status(s.Name, doc.active(last), request)
		since := max(now.Sub(started), 0)
		status.SpecElapsed += since
		if status.Task != "" {
			status.Attempts++
			status.TaskElapsed += since
		}
		return status
	}
}

// attribute decides which task an iteration worked on, from spec.md as it stood
// before and after and from the report, nil if there was no valid one. spec.md
// has the last word; where the report differs, that is returned as well.
func attribute(before, after Document, report *Report) (worked, disagreement string) {
	// A task merely added to the list has not moved.
	moved := func(id string) bool {
		was, is := before.marker(id), after.marker(id)
		return was != is && (was != "" || is != markerTodo)
	}
	var differences []string
	named := ""
	if report != nil {
		named = report.Task
		switch complete := after.State == completeState; {
		case report.Outcome == Complete && !complete:
			differences = append(differences, "the report says complete but the spec is "+after.State)
		case report.Outcome != Complete && complete:
			differences = append(differences, fmt.Sprintf("the report says %s but the spec is Complete", report.Outcome))
		}
	}
	// The named task stands if it is underway, or moved in this iteration.
	if after.marker(named) != "" && (after.underway(named) || moved(named)) {
		return named, strings.Join(differences, "; ")
	}
	// Otherwise a task whose marker moved, one still underway first; failing
	// that, the one underway.
	for _, t := range after.Tasks {
		if t.ID == "" || !moved(t.ID) {
			continue
		}
		if after.underway(t.ID) {
			worked = t.ID
			break
		}
		if worked == "" {
			worked = t.ID
		}
	}
	if worked == "" {
		worked = after.active(before.active(""))
	}
	if named != "" {
		shown := worked
		if shown == "" {
			shown = "no task"
		}
		differences = append(differences, fmt.Sprintf("the report names task %s but spec.md shows %s", named, shown))
	}
	return worked, strings.Join(differences, "; ")
}
