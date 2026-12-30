package loop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

func TestDelay(t *testing.T) {
	p := func(points float64, minutes, remaining int) Prediction {
		return Prediction{Basis: FromSpec, Usage: points, Duration: time.Duration(minutes) * time.Minute, Remaining: remaining}
	}
	for name, c := range map[string]struct {
		p     Prediction
		used  float64
		reset time.Duration
		want  time.Duration
	}{
		"no prediction":              {Prediction{}, 90, time.Hour, 0},
		"the loop fits":              {p(2, 10, 5), 80, 4 * time.Hour, 0},
		"the reset comes first":      {p(2, 10, 50), 80, time.Hour, 0},
		"spread over the window":     {p(5, 10, 50), 50, 4 * time.Hour, 14 * time.Minute},
		"less than an iteration":     {p(10, 20, 50), 95, 2 * time.Hour, 110 * time.Minute},
		"nothing left":               {p(10, 20, 50), 100, 2 * time.Hour, 2 * time.Hour},
		"the reset has passed":       {p(10, 20, 50), 100, -time.Minute, 0},
		"no fixed threshold applies": {p(0.5, 10, 2), 99, 4 * time.Hour, 0},
	} {
		if got := delay(c.p, c.used, c.reset); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

// pacedRun is an engine whose spec already has iterations of 10 minutes and 5 points.
type pacedRun struct {
	t        *testing.T
	engine   Engine
	now      time.Time
	used     float64
	readErr  error
	waits    []time.Time
	messages []string
	warnings []error
	onWait   func() error
}

func newPacedRun(t *testing.T) *pacedRun {
	root := t.TempDir()
	dir := filepath.Join(root, ".local", "specs", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("**State:** In progress\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	spec, err := Find(root, "demo")
	if err != nil {
		t.Fatal(err)
	}
	s := &recorded{t: t, root: spec.Root, started: windowReset.Add(-5 * time.Hour)}
	for range minSamples {
		s.add("demo", "T1", 10, 10, 15)
	}
	r := &pacedRun{t: t, now: windowReset.Add(-4 * time.Hour), used: 50}
	r.engine = Engine{Spec: spec, Limit: 50,
		Paused: func(m string) { r.messages = append(r.messages, m) },
		Warned: func(m string) { r.messages = append(r.messages, m) },
		Pacer: &Pacer{
			Read: func(context.Context) (usage.Reading, error) { return reading(r.used), r.readErr },
			Now:  func() time.Time { return r.now },
			Wait: func(_ context.Context, until time.Time) error {
				r.waits = append(r.waits, until)
				r.now = until
				if r.onWait != nil {
					return r.onWait()
				}
				return nil
			},
		},
	}
	return r
}

func (r *pacedRun) hold() error {
	return r.engine.hold(context.Background(), 2, 1, r.now, func(err error) { r.warnings = append(r.warnings, err) })
}

func (r *pacedRun) pauses() []PauseRecord {
	r.t.Helper()
	data, err := os.ReadFile(PausePath(r.engine.Spec.Root))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		r.t.Fatal(err)
	}
	var out []PauseRecord
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var p PauseRecord
		if err := json.Unmarshal([]byte(line), &p); err != nil {
			r.t.Fatal(err)
		}
		out = append(out, p)
	}
	return out
}

func TestHoldServesADelayOnce(t *testing.T) {
	r := newPacedRun(t)
	start := r.now
	if err := r.hold(); err != nil {
		t.Fatal(err)
	}
	want := start.Add(14 * time.Minute)
	if len(r.waits) != 1 || !r.waits[0].Equal(want) {
		t.Fatalf("waited until %v, want %v", r.waits, want)
	}
	if len(r.messages) != 1 || !strings.Contains(r.messages[0], "50% used") || !strings.Contains(r.messages[0], "5.0 points and 10m0s an iteration from 3 of this spec") {
		t.Errorf("reported %q", r.messages)
	}
	p := r.pauses()
	if len(p) != 1 || p[0].Kind != "pace" || p[0].Iteration != 2 || p[0].Ended.Sub(p[0].Started) != 14*time.Minute {
		t.Errorf("recorded %+v", p)
	}
	records, err := ReadRecords(r.engine.Spec.Root)
	if err != nil || len(records) != minSamples {
		t.Errorf("a delay reached the iteration log: %d, %v", len(records), err)
	}
}

func TestHoldAccountsForOtherSessions(t *testing.T) {
	r := newPacedRun(t)
	r.onWait = func() error { r.used = 75; return nil }
	start := r.now
	if err := r.hold(); err != nil {
		t.Fatal(err)
	}
	// 25 points are five iterations, spread over the four hours from the anchor.
	want := start.Add(38 * time.Minute)
	if len(r.waits) != 2 || !r.waits[1].Equal(want) {
		t.Fatalf("waited until %v, want a second wait until %v", r.waits, want)
	}
}

func TestHoldInterrupted(t *testing.T) {
	r := newPacedRun(t)
	r.onWait = func() error { return context.Canceled }
	if err := r.hold(); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
	if len(r.pauses()) != 1 {
		t.Error("an interrupted delay was not recorded")
	}
}

func TestHoldWithoutUsageDoesNotPace(t *testing.T) {
	r := newPacedRun(t)
	r.readErr = errors.New("nope")
	if err := r.hold(); err != nil || len(r.waits) != 0 || len(r.warnings) != 1 {
		t.Fatalf("%v, waits %v, warnings %v", err, r.waits, r.warnings)
	}
}

func TestRunInterruptedWhilePacingEndsInterrupted(t *testing.T) {
	r := newPacedRun(t)
	r.onWait = func() error { return context.Canceled }
	var started int
	r.engine.Agent = AgentFunc(func(context.Context, string) (json.RawMessage, error) {
		if len(r.waits) != 0 {
			t.Error("the run's first iteration was held back")
		}
		started++
		return json.RawMessage(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"ok"}`), nil
	})
	result, err := r.engine.Run(context.Background())
	if err != nil || result.Ending != EndInterrupted || started != 1 || len(r.waits) != 1 {
		t.Fatalf("%+v, %v; %d started, waits %v", result, err, started, r.waits)
	}
}

func TestWaitUntil(t *testing.T) {
	if err := WaitUntil(context.Background(), time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := WaitUntil(ctx, time.Now().Add(time.Hour)); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
