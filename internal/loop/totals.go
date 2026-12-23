package loop

import "time"

// Totals is what a set of recorded iterations adds up to.
type Totals struct {
	Iterations int
	Phases     map[Phase]int // the empty phase counts iterations with none recorded
	// Retries are the iterations a task took in a phase beyond its first. One
	// cut off by a usage limit is not a retry.
	Retries int
	Working time.Duration
	Input   int64
	Output  int64
	Cache   struct{ Read, Write int64 }
	Cost    float64
	// Unmeasured counts the iterations missing a token count or the cost. The
	// sums above are of what was reported.
	Unmeasured int
}

// TaskKey identifies a task within a repository's records. Task is empty for
// iterations attributed to none.
type TaskKey struct{ Spec, Task string }

// Derive totals records for each task and for each spec.
func Derive(records []Record) (tasks map[TaskKey]Totals, specs map[string]Totals) {
	tasks, specs = map[TaskKey]Totals{}, map[string]Totals{}
	type attempt struct {
		TaskKey
		Phase Phase
	}
	tried := map[attempt]bool{}
	for _, r := range records {
		retry := false
		limited := r.Usage != nil && r.Usage.LimitReached
		if r.Worked != "" && r.Phase != "" && !limited {
			a := attempt{TaskKey{r.Spec, r.Worked}, r.Phase}
			retry, tried[a] = tried[a], true
		}
		key := TaskKey{r.Spec, r.Worked}
		task, spec := tasks[key], specs[r.Spec]
		task.add(r, retry)
		spec.add(r, retry)
		tasks[key], specs[r.Spec] = task, spec
	}
	return tasks, specs
}

func (t *Totals) add(r Record, retry bool) {
	t.Iterations++
	if t.Phases == nil {
		t.Phases = map[Phase]int{}
	}
	t.Phases[r.Phase]++
	if retry {
		t.Retries++
	}
	t.Working += max(r.Ended.Sub(r.Started), 0)
	if r.Usage == nil {
		t.Unmeasured++
		return
	}
	complete := true
	sum := func(into *int64, v *int64) {
		if v == nil {
			complete = false
			return
		}
		*into += *v
	}
	sum(&t.Input, r.Usage.Input)
	sum(&t.Output, r.Usage.Output)
	sum(&t.Cache.Read, r.Usage.CacheRead)
	sum(&t.Cache.Write, r.Usage.CacheWrite)
	if r.Usage.Cost == nil {
		complete = false
	} else {
		t.Cost += *r.Usage.Cost
	}
	if !complete {
		t.Unmeasured++
	}
}
