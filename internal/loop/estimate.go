package loop

import (
	"math"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

// Basis is what a prediction was made from.
type Basis string

const (
	// NoBasis is no prediction: nothing measured says what an iteration uses.
	NoBasis Basis = ""
	// FromSpec is the spec's own recorded iterations.
	FromSpec Basis = "spec"
	// FromHistory is recorded iterations of every spec, for want of enough of
	// this one's.
	FromHistory Basis = "history"
	// FromWindow is how far the current 5-hour window has moved, for want of
	// enough recorded iterations.
	FromWindow Basis = "window"
)

const (
	// minSamples is the fewest measured iterations an empirical estimate is made from.
	minSamples = 3
	// maxSamples keeps an estimate to recent work, as models and specs change.
	maxSamples = 30
)

// Prediction is what the rest of a run is expected to take.
type Prediction struct {
	Basis   Basis
	Samples int // the iterations it was made from
	// Usage is the percentage points of the 5-hour window one iteration uses,
	// and Duration is how long one works for. Both are zero with NoBasis.
	Usage    float64
	Duration time.Duration
	// Remaining is how many iterations are expected, never more than the run
	// has left. Tasks is how many finished tasks that expectation is from; with
	// none, the run is expected to use all it has left.
	Remaining int
	Tasks     int
}

// Predict estimates what is left of a run of spec, which has left iterations
// before its limit, from the repository's records and a current reading.
func Predict(records []Record, spec string, doc Document, left int, now usage.Reading) Prediction {
	var own, all []Record
	for _, r := range records {
		if !measurable(r) {
			continue
		}
		all = append(all, r)
		if r.Spec == spec {
			own = append(own, r)
		}
	}
	// Samples that all measured as no change say nothing of what an iteration
	// uses, however many there are.
	var p Prediction
	if len(own) >= minSamples {
		p = average(own, FromSpec)
	}
	if p.Usage == 0 && len(all) >= minSamples {
		p = average(all, FromHistory)
	}
	if p.Usage == 0 {
		p = fromWindow(records, now.FiveHour)
	}
	p.Remaining, p.Tasks = remaining(records, spec, doc, max(left, 0))
	return p
}

// measurable reports whether an iteration ran its course within one 5-hour
// window that was read on both sides of it.
func measurable(r Record) bool {
	if r.Usage == nil || r.Usage.LimitReached || r.Outcome == Failed || r.Outcome == Interrupted || !r.Ended.After(r.Started) {
		return false
	}
	before, after := r.Usage.FiveHour.Before, r.Usage.FiveHour.After
	return before.Used != nil && after.Used != nil && *after.Used >= *before.Used &&
		before.ResetsAt != nil && after.ResetsAt != nil && sameReset(*before.ResetsAt, *after.ResetsAt)
}

// sameReset allows for the sources of a reset time differing in precision.
func sameReset(a, b time.Time) bool { return a.Sub(b).Abs() < time.Minute }

// average takes the mean rather than the median: utilization is often reported
// in whole points, so most short iterations measure as no change at all.
func average(samples []Record, basis Basis) Prediction {
	samples = samples[max(len(samples)-maxSamples, 0):]
	var used float64
	var working time.Duration
	for _, r := range samples {
		used += *r.Usage.FiveHour.After.Used - *r.Usage.FiveHour.Before.Used
		working += r.Ended.Sub(r.Started)
	}
	n := len(samples)
	return Prediction{Basis: basis, Samples: n, Usage: used / float64(n), Duration: working / time.Duration(n)}
}

// fromWindow spreads the change since the first iteration recorded in the
// current window over the iterations since. Until there has been a change,
// there is no prediction.
func fromWindow(records []Record, current usage.Window) Prediction {
	if current.Used == nil || current.ResetsAt.IsZero() {
		return Prediction{}
	}
	var first *float64
	var n int
	var working time.Duration
	for _, r := range records {
		if first == nil {
			if r.Usage == nil {
				continue
			}
			before := r.Usage.FiveHour.Before
			if before.Used == nil || before.ResetsAt == nil || !sameReset(*before.ResetsAt, current.ResetsAt) {
				continue
			}
			first = before.Used
		}
		n++
		working += max(r.Ended.Sub(r.Started), 0)
	}
	if first == nil || *current.Used <= *first || working <= 0 {
		return Prediction{}
	}
	return Prediction{Basis: FromWindow, Samples: n, Usage: (*current.Used - *first) / float64(n), Duration: working / time.Duration(n)}
}

// remaining expects each unfinished task to take as many iterations as
// finished tasks have: this spec's if it has finished any, otherwise those of
// completed specs.
func remaining(records []Record, spec string, doc Document, left int) (iterations, tasks int) {
	totals, _ := Derive(records)
	complete := map[string]bool{}
	for _, r := range records {
		complete[r.Spec] = r.State == completeState
	}
	finished := map[TaskKey]bool{}
	for _, t := range doc.Tasks {
		if t.Marker == markerDone {
			finished[TaskKey{spec, t.ID}] = true
		}
	}
	var own, earlier, ownTasks, earlierTasks int
	for key, t := range totals {
		switch {
		case key.Task == "":
		case finished[key]:
			own, ownTasks = own+t.Iterations, ownTasks+1
		case key.Spec != spec && complete[key.Spec]:
			earlier, earlierTasks = earlier+t.Iterations, earlierTasks+1
		}
	}
	if ownTasks == 0 {
		own, ownTasks = earlier, earlierTasks
	}
	if ownTasks == 0 || len(doc.Tasks) == 0 {
		return left, 0
	}
	perTask := float64(own) / float64(ownTasks)
	var expected float64
	for _, t := range doc.Tasks {
		if t.Marker != markerDone {
			// A task that has already overrun still needs at least one more.
			expected += max(perTask-float64(totals[TaskKey{spec, t.ID}].Iterations), 1)
		}
	}
	// With every task done, completing the spec is still an iteration.
	return min(int(math.Ceil(max(expected, 1))), left), ownTasks
}
