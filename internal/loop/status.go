package loop

import (
	"fmt"
	"maps"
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
	// A usage limit cutting an iteration off says nothing of the task.
	if r.Usage == nil || !r.Usage.LimitReached {
		t.attempts++
	}
	t.elapsed += took
	h.tasks[r.Worked] = t
}

// readHistory totals the spec's records. A line that cannot be decoded, such as
// one cut short by a crash, is left out.
func readHistory(s Spec) (history, error) {
	var h history
	records, err := ReadRecords(s.Root)
	for _, r := range records {
		if r.Spec == s.Name {
			h.add(r)
		}
	}
	return h, err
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
// that a task the session has just taken up is shown: one whose marker has moved
// since the iteration started, as attribute would count it, or else the one
// underway.
func watch(s Spec, h history, request Request, started time.Time, before Document, last string) func(time.Time) Status {
	// The display asks from its own goroutine while the run adds to its totals.
	h.tasks = maps.Clone(h.tasks)
	doc := before
	return func(now time.Time) Status {
		if latest, err := s.Read(); err == nil {
			doc = latest
		}
		task := taken(before, doc)
		if task == "" {
			task = doc.active(last)
		}
		status := h.status(s.Name, task, request)
		since := max(now.Sub(started), 0)
		status.SpecElapsed += since
		if status.Task != "" {
			status.Attempts++
			status.TaskElapsed += since
		}
		return status
	}
}

// moved reports whether the task's marker changed. A task merely added to the
// list has not moved.
func moved(before, after Document, id string) bool {
	was, is := before.marker(id), after.marker(id)
	return was != is && (was != "" || is != markerTodo)
}

// taken is the task whose marker moved, one still underway first. It is empty if
// none did.
func taken(before, after Document) string {
	first := ""
	for _, t := range after.Tasks {
		if t.ID == "" || !moved(before, after, t.ID) {
			continue
		}
		if after.underway(t.ID) {
			return t.ID
		}
		if first == "" {
			first = t.ID
		}
	}
	return first
}

// attribute decides which task an iteration worked on, from spec.md as it stood
// before and after and from the report, nil if there was no valid one. spec.md
// has the last word; where the report differs, that is returned as well. A
// report from a review, fix or rework says nothing about whether the spec is
// complete, so only its task is compared.
func attribute(before, after Document, report *Report, kind Kind) (worked, disagreement string) {
	var differences []string
	named := ""
	if report != nil {
		named = report.Task
		switch complete := after.State == completeState; {
		case kind != KindWork:
		case report.Outcome == Complete && !complete:
			differences = append(differences, "the report says complete but the spec is "+after.State)
		case report.Outcome != Complete && complete:
			differences = append(differences, fmt.Sprintf("the report says %s but the spec is Complete", report.Outcome))
		}
	}
	// The named task stands if it is underway, or moved in this iteration.
	if after.marker(named) != "" && (after.underway(named) || moved(before, after, named)) {
		return named, strings.Join(differences, "; ")
	}
	// Otherwise a task whose marker moved; failing that, the one underway.
	if worked = taken(before, after); worked == "" {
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
