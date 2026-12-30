package loop

import (
	"fmt"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

var windowReset = time.Date(2026, 12, 17, 13, 0, 0, 0, time.UTC)

// recorded writes iterations to a log and reads them back, so that estimates
// are made from the format as it is stored.
type recorded struct {
	t       *testing.T
	root    string
	started time.Time
}

func newRecorded(t *testing.T) *recorded {
	return &recorded{t: t, root: t.TempDir(), started: windowReset.Add(-4 * time.Hour)}
}

func (s *recorded) add(spec, task string, minutes int, before, after float64, change ...func(*Record)) {
	s.t.Helper()
	reset := windowReset
	r := Record{Spec: spec, Worked: task, Phase: Implementation, Outcome: Progress, State: "In progress",
		Started: s.started, Ended: s.started.Add(time.Duration(minutes) * time.Minute),
		Usage: &usage.Measurement{FiveHour: usage.Change{
			Before: usage.Point{Used: &before, ResetsAt: &reset},
			After:  usage.Point{Used: &after, ResetsAt: &reset},
		}},
	}
	for _, f := range change {
		f(&r)
	}
	s.started = r.Ended
	if err := appendRecord(s.root, r); err != nil {
		s.t.Fatal(err)
	}
}

func (s *recorded) records() []Record {
	s.t.Helper()
	records, err := ReadRecords(s.root)
	if err != nil {
		s.t.Fatal(err)
	}
	return records
}

func reading(used float64) usage.Reading {
	return usage.Reading{FiveHour: usage.Window{Used: &used, ResetsAt: windowReset}}
}

func TestPredictsFromTheSpecsOwnRecords(t *testing.T) {
	s := newRecorded(t)
	s.add("earlier", "T1", 60, 0, 30)
	s.add("demo", "T1", 6, 30, 30)
	s.add("demo", "T1", 8, 30, 33)
	s.add("demo", "T2", 10, 33, 36)
	got := Predict(s.records(), "demo", Document{}, 40, reading(36))
	want := Prediction{Basis: FromSpec, Samples: 3, Usage: 2, Duration: 8 * time.Minute, Remaining: 40}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestPredictsFromEarlierSpecsForANewOne(t *testing.T) {
	s := newRecorded(t)
	s.add("earlier", "T1", 10, 0, 4)
	s.add("earlier", "T1", 20, 4, 6)
	s.add("other", "T1", 30, 6, 12)
	got := Predict(s.records(), "new", Document{}, 40, usage.Reading{})
	want := Prediction{Basis: FromHistory, Samples: 3, Usage: 4, Duration: 20 * time.Minute, Remaining: 40}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestPredictsFromRecentRecords(t *testing.T) {
	s := newRecorded(t)
	s.add("demo", "T1", 100, 0, 90)
	for range maxSamples {
		s.add("demo", "T1", 5, 10, 11)
	}
	got := Predict(s.records(), "demo", Document{}, 40, usage.Reading{})
	if got.Samples != maxSamples || got.Usage != 1 || got.Duration != 5*time.Minute {
		t.Errorf("got %+v", got)
	}
}

func TestLeavesOutIterationsThatMeasureNothing(t *testing.T) {
	later := windowReset.Add(5 * time.Hour)
	for name, change := range map[string]func(*Record){
		"before usage was recorded": func(r *Record) { r.Usage = nil },
		"cut off by a limit":        func(r *Record) { r.Usage.LimitReached = true },
		"failed":                    func(r *Record) { r.Outcome = Failed },
		"interrupted":               func(r *Record) { r.Outcome = Interrupted },
		"no reading before":         func(r *Record) { r.Usage.FiveHour.Before = usage.Point{} },
		"no reading after":          func(r *Record) { r.Usage.FiveHour.After = usage.Point{} },
		"no reset time":             func(r *Record) { r.Usage.FiveHour.After.ResetsAt = nil },
		"across a reset":            func(r *Record) { r.Usage.FiveHour.After.ResetsAt = &later },
		"utilization fell":          func(r *Record) { low := 1.0; r.Usage.FiveHour.After.Used = &low },
	} {
		t.Run(name, func(t *testing.T) {
			s := newRecorded(t)
			s.add("demo", "T1", 5, 10, 12)
			s.add("demo", "T1", 5, 12, 14)
			s.add("demo", "T1", 5, 14, 16, change)
			if got := Predict(s.records(), "demo", Document{}, 40, usage.Reading{}); got.Basis != NoBasis {
				t.Errorf("got %+v", got)
			}
		})
	}
}

func TestColdStartWaitsForTheWindowToMove(t *testing.T) {
	s := newRecorded(t)
	none := func(name string, now usage.Reading) {
		t.Helper()
		if got := Predict(s.records(), "demo", Document{}, 40, now); got.Basis != NoBasis || got.Usage != 0 {
			t.Errorf("%s: %+v", name, got)
		}
	}
	none("no records", reading(20))
	s.add("demo", "T1", 10, 20, 20)
	none("no change", reading(20))
	none("no reading", usage.Reading{})
	none("another window", usage.Reading{FiveHour: usage.Window{Used: reading(90).FiveHour.Used, ResetsAt: windowReset.Add(5 * time.Hour)}})

	// Another session's use counts, and so does an iteration that was not read afterwards.
	s.add("demo", "T1", 20, 20, 0, func(r *Record) { r.Usage.FiveHour.After = usage.Point{} })
	got := Predict(s.records(), "demo", Document{}, 40, reading(26))
	want := Prediction{Basis: FromWindow, Samples: 2, Usage: 3, Duration: 15 * time.Minute, Remaining: 40}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestRecordsOfNoChangeAreTooFew(t *testing.T) {
	s := newRecorded(t)
	for range minSamples {
		s.add("demo", "T1", 5, 20, 20)
	}
	if got := Predict(s.records(), "demo", Document{}, 40, reading(20)); got.Basis != NoBasis {
		t.Errorf("window unmoved: %+v", got)
	}
	if got := Predict(s.records(), "demo", Document{}, 40, reading(26)); got.Basis != FromWindow || got.Usage != 2 {
		t.Errorf("window moved: %+v", got)
	}
	s.add("earlier", "T1", 5, 20, 24)
	if got := Predict(s.records(), "demo", Document{}, 40, reading(26)); got.Basis != FromHistory || got.Usage != 1 {
		t.Errorf("history moved: %+v", got)
	}
}

func TestExpectedIterations(t *testing.T) {
	doc := func(markers ...string) Document {
		var d Document
		for i, m := range markers {
			d.Tasks = append(d.Tasks, Task{ID: fmt.Sprintf("T%d", i+1), Marker: m})
		}
		return d
	}
	completed := func(r *Record) { r.State = completeState }
	s := newRecorded(t)
	check := func(name string, d Document, left, iterations, tasks int) {
		t.Helper()
		got := Predict(s.records(), "demo", d, left, usage.Reading{})
		if got.Remaining != iterations || got.Tasks != tasks {
			t.Errorf("%s: got %d from %d tasks, want %d from %d", name, got.Remaining, got.Tasks, iterations, tasks)
		}
	}
	check("nothing finished", doc("[ ]", "[ ]"), 40, 40, 0)

	s.add("unfinished", "T1", 5, 0, 1)
	check("only an unfinished spec", doc("[ ]"), 40, 40, 0)

	// Two tasks over six iterations.
	for range 4 {
		s.add("earlier", "T1", 5, 0, 1)
	}
	s.add("earlier", "T2", 5, 0, 1)
	s.add("earlier", "T2", 5, 0, 1, completed)
	check("from a completed spec", doc("[ ]", "[ ]", "[ ]"), 40, 9, 2)
	check("capped by the run", doc("[ ]", "[ ]", "[ ]"), 4, 4, 2)
	check("no tasks listed", Document{}, 40, 40, 0)

	s.add("demo", "T1", 5, 0, 1)
	s.add("demo", "T1", 5, 0, 1)
	check("own finished task is preferred", doc("[X]", "[ ]", "[ ]"), 40, 4, 1)
	s.add("demo", "T2", 5, 0, 1)
	check("time already spent counts", doc("[X]", "[P]", "[ ]"), 40, 3, 1)
	for range 3 {
		s.add("demo", "T2", 5, 0, 1)
	}
	check("an overrun task needs one more", doc("[X]", "[C]"), 40, 1, 1)
}
