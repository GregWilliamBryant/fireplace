package loop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

func TestDerivesTotalsFromTheLog(t *testing.T) {
	root := t.TempDir()
	start := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	n, cost := int64(10), 0.25
	measured := &usage.Measurement{Spend: usage.Spend{Input: &n, Output: &n, CacheRead: &n, CacheWrite: &n, Cost: &cost}}
	limited := *measured
	limited.LimitReached = true
	record := func(spec, task string, phase Phase, u *usage.Measurement) Record {
		return Record{Spec: spec, Worked: task, Phase: phase, Usage: u, Started: start, Ended: start.Add(time.Minute), Outcome: Progress}
	}
	// A line written before usage was recorded, and one cut short.
	if err := os.MkdirAll(toolDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"spec":"a","iteration":1,"started":"2026-12-17T08:00:00Z","ended":"2026-12-17T08:01:00Z","outcome":"progress","state":"In progress","worked":"T1"}` + "\n" + `{"spec":"a","itera` + "\n"
	if err := os.WriteFile(LogPath(root), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, r := range []Record{
		record("a", "T1", Implementation, measured),
		record("a", "T1", Implementation, &limited),
		record("a", "T1", Implementation, measured),
		record("a", "T1", Delivery, measured),
		record("a", "T2", Implementation, &usage.Measurement{}),
		record("b", "T1", Implementation, measured),
	} {
		if err := appendRecord(root, r); err != nil {
			t.Fatal(err)
		}
	}
	records, err := ReadRecords(root)
	if err != nil {
		t.Fatal(err)
	}
	tasks, specs := Derive(records)

	want := Totals{Iterations: 5, Phases: map[Phase]int{"": 1, Implementation: 3, Delivery: 1}, Retries: 1,
		Working: 5 * time.Minute, Input: 40, Output: 40, Cost: 1, Unmeasured: 1}
	want.Cache.Read, want.Cache.Write = 40, 40
	if got := tasks[TaskKey{"a", "T1"}]; !reflect.DeepEqual(got, want) {
		t.Errorf("task a/T1\n got %+v\nwant %+v", got, want)
	}
	want.Iterations, want.Working, want.Unmeasured = 6, 6*time.Minute, 2
	want.Phases[Implementation] = 4
	if got := specs["a"]; !reflect.DeepEqual(got, want) {
		t.Errorf("spec a\n got %+v\nwant %+v", got, want)
	}
	if got := specs["b"]; got.Iterations != 1 || got.Retries != 0 {
		t.Errorf("spec b: %+v", got)
	}
}

func TestRecordsMeasurementHoweverAnIterationEnds(t *testing.T) {
	for _, tt := range []struct {
		name    string
		outcome Outcome
		run     func(cancel context.CancelFunc) (json.RawMessage, error)
	}{
		{"progress", Progress, func(context.CancelFunc) (json.RawMessage, error) {
			return json.RawMessage(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"worked"}`), nil
		}},
		{"unknown", Unknown, func(context.CancelFunc) (json.RawMessage, error) { return nil, nil }},
		{"failed", Failed, func(context.CancelFunc) (json.RawMessage, error) { return nil, errors.New("boom") }},
		{"interrupted", Interrupted, func(cancel context.CancelFunc) (json.RawMessage, error) {
			cancel()
			return nil, context.Canceled
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".local", "specs", "demo")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("**State:** In progress\n\n## Tasks\n\n- [C] T1 - a\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			spec, err := Find(root, "demo")
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			used := 42.0
			engine := Engine{Spec: spec, Limit: 1,
				Agent: AgentFunc(func(context.Context, string) (json.RawMessage, error) { return tt.run(cancel) }),
				Measure: func(context.Context) func(context.Context) usage.Measurement {
					return func(context.Context) usage.Measurement {
						return usage.Measurement{FiveHour: usage.Change{After: usage.Point{Used: &used}}}
					}
				},
			}
			if _, err := engine.Run(ctx); err != nil {
				t.Fatal(err)
			}
			records, err := ReadRecords(root)
			if err != nil || len(records) != 1 {
				t.Fatalf("%v, %+v", err, records)
			}
			r := records[0]
			if r.Outcome != tt.outcome || r.Worked != "T1" || r.Phase != Delivery {
				t.Errorf("got %+v", r)
			}
			if r.Usage == nil || r.Usage.FiveHour.After.Used == nil || *r.Usage.FiveHour.After.Used != 42 || r.Usage.Cost != nil {
				t.Errorf("usage %+v", r.Usage)
			}
		})
	}
}
