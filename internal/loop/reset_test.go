package loop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

// resetRun is a run whose sessions and usage readings are scripted.
type resetRun struct {
	*pacedRun
	reading  usage.Reading
	sessions []error // what each session ends with; nil is a report of progress
	turns    []string
}

func newResetRun(t *testing.T, sessions ...error) *resetRun {
	r := &resetRun{pacedRun: newPacedRun(t), sessions: sessions}
	r.reading = r.window(50, time.Hour, 20, 48*time.Hour)
	r.engine.Limit = len(sessions)
	r.engine.Pacer.Read = func(context.Context) (usage.Reading, error) { return r.reading, r.readErr }
	r.engine.Agent = AgentFunc(func(_ context.Context, turn string) (json.RawMessage, error) {
		err := r.sessions[len(r.turns)]
		r.turns = append(r.turns, turn)
		if err != nil {
			return nil, err
		}
		return json.RawMessage(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"ok"}`), nil
	})
	return r
}

func (r *resetRun) window(five float64, fiveIn time.Duration, week float64, weekIn time.Duration) usage.Reading {
	return usage.Reading{
		FiveHour: usage.Window{Used: &five, ResetsAt: r.now.Add(fiveIn)},
		Weekly:   usage.Window{Used: &week, ResetsAt: r.now.Add(weekIn)},
		Extra:    usage.ExtraDisabled,
	}
}

func TestRunAfterAResetStartsOnlyIfPaidUsageIsRuledOut(t *testing.T) {
	room, spent := 3.0, 100.0
	for name, c := range map[string]struct {
		after   usage.Reading
		readErr error
		starts  bool
	}{
		"disabled, window still shown full": {usage.Reading{FiveHour: usage.Window{Used: &spent}, Extra: usage.ExtraDisabled}, nil, true},
		"enabled, room in both":             {usage.Reading{FiveHour: usage.Window{Used: &room}, Weekly: usage.Window{Used: &room}, Extra: usage.ExtraEnabled}, nil, true},
		"unknown, room in both":             {usage.Reading{FiveHour: usage.Window{Used: &room}, Weekly: usage.Window{Used: &room}}, nil, true},
		"enabled, window still shown full":  {usage.Reading{FiveHour: usage.Window{Used: &spent}, Weekly: usage.Window{Used: &room}, Extra: usage.ExtraEnabled}, nil, false},
		"unknown, window missing":           {usage.Reading{FiveHour: usage.Window{Used: &room}}, nil, false},
		"unreadable":                        {usage.Reading{}, errors.New("nope"), false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResetRun(t, nil)
			r.reading = r.window(100, time.Hour, 20, 48*time.Hour)
			r.onWait = func() error {
				if len(r.waits) == 1 {
					r.reading, r.readErr = c.after, c.readErr
				}
				return nil
			}
			if c.starts {
				r.run(EndLimit)
				if len(r.waits) != 1 || len(r.turns) != 1 {
					t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
				}
				return
			}
			result := r.run(EndUsage)
			if len(r.turns) != 0 || len(r.waits) != 1+paidChecks || !strings.Contains(result.Detail, "cannot rule out paid extra usage") {
				t.Fatalf("%d iterations, waited until %v; %s", len(r.turns), r.waits, result)
			}
		})
	}
}

func TestRunResumesOncePaidUsageCanBeRuledOut(t *testing.T) {
	r := newResetRun(t, nil)
	r.reading = r.window(100, time.Hour, 20, 48*time.Hour)
	r.onWait = func() error {
		switch len(r.waits) {
		case 1:
			r.readErr = errors.New("no network yet")
		case 2:
			r.readErr, r.reading = nil, r.window(2, 5*time.Hour, 20, 48*time.Hour)
		}
		return nil
	}
	r.run(EndLimit)
	if len(r.waits) != 2 || len(r.turns) != 1 {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
}

func TestRunDoesNotRetryACutOffIterationOnUnknownExtraUsage(t *testing.T) {
	r := newResetRun(t, nil, nil)
	r.sessions = []error{&usage.LimitError{Limit: usage.FiveHour, ResetsAt: r.now.Add(-time.Second)}, nil}
	five := 40.0
	r.onWait = func() error {
		r.reading = usage.Reading{FiveHour: usage.Window{Used: &five}}
		return nil
	}
	r.run(EndUsage)
	if len(r.turns) != 1 {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
}

func (r *resetRun) run(want Ending) Result {
	r.t.Helper()
	result, err := r.engine.Run(context.Background())
	if err != nil || result.Ending != want {
		r.t.Fatalf("got %+v, %v; want ending %s", result, err, want)
	}
	return result
}

func (r *resetRun) resets() []PauseRecord {
	var out []PauseRecord
	for _, p := range r.pauses() {
		if p.Kind == "reset" {
			out = append(out, p)
		}
	}
	return out
}

func TestRunWaitsForAFullWindowBeforeItsFirstIteration(t *testing.T) {
	for name, c := range map[string]struct {
		five, week float64
		want       time.Duration
	}{
		"5-hour": {100, 20, time.Hour},
		"weekly": {50, 100, 48 * time.Hour},
		"both":   {100, 100, 48 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			r := newResetRun(t, nil)
			start := r.now
			r.reading = r.window(c.five, time.Hour, c.week, 48*time.Hour)
			r.onWait = func() error {
				if len(r.turns) != 0 {
					t.Error("an iteration started before the reset")
				}
				return nil
			}
			r.run(EndLimit)
			if len(r.waits) != 1 || !r.waits[0].Equal(start.Add(c.want)) || len(r.turns) != 1 {
				t.Fatalf("waited until %v with %d iterations", r.waits, len(r.turns))
			}
			if p := r.resets(); len(p) != 1 || p[0].Ended.Sub(p[0].Started) != c.want {
				t.Errorf("recorded %+v", p)
			}
			if len(r.messages) != 1 || !strings.Contains(r.messages[0], "reached: waiting until ") {
				t.Errorf("reported %q", r.messages)
			}
		})
	}
}

func TestRunStartsIterationsUntilALimitIsFull(t *testing.T) {
	r := newResetRun(t, nil)
	r.reading = r.window(99.9, time.Hour, 99.9, 48*time.Hour)
	r.run(EndLimit)
	if len(r.waits) != 0 {
		t.Fatalf("waited until %v", r.waits)
	}
}

func TestRunWaitsForTheNewlyReportedReset(t *testing.T) {
	r := newResetRun(t, nil)
	start := r.now
	r.reading = r.window(100, time.Hour, 20, 48*time.Hour)
	r.onWait = func() error {
		if len(r.waits) == 1 {
			r.reading = r.window(100, 2*time.Hour, 20, 48*time.Hour)
		}
		return nil
	}
	r.run(EndLimit)
	if len(r.waits) != 2 || !r.waits[1].Equal(start.Add(3*time.Hour)) {
		t.Fatalf("waited until %v", r.waits)
	}
}

func TestRunResumesAfterAnIterationIsCutOff(t *testing.T) {
	r := newResetRun(t, nil, nil)
	reset := r.now.Add(30 * time.Minute)
	cut := &usage.LimitError{Limit: usage.FiveHour, ResetsAt: reset, Message: "session limit"}
	r.sessions = []error{cut, nil}
	r.run(EndLimit)
	// The reading still shows the window as it was before the cut.
	if len(r.turns) != 2 || len(r.waits) == 0 || !r.waits[0].Equal(reset) {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
	if !strings.Contains(r.turns[1], `"outcome":"limited"`) {
		t.Errorf("the next iteration was told %s", r.turns[1])
	}
	records, err := ReadRecords(r.engine.Spec.Root)
	if err != nil {
		t.Fatal(err)
	}
	got := records[len(records)-2]
	if got.Outcome != Limited || got.Usage == nil || !got.Usage.LimitReached || got.Error != "session limit" {
		t.Errorf("recorded %+v", got)
	}
}

func TestRunChecksAgainWhenTheReportedResetHasPassed(t *testing.T) {
	r := newResetRun(t, nil, nil)
	start := r.now
	r.sessions = []error{&usage.LimitError{Limit: usage.FiveHour, ResetsAt: start.Add(-time.Second)}, nil}
	r.run(EndLimit)
	if len(r.turns) != 2 || len(r.waits) == 0 || !r.waits[0].Equal(start.Add(usage.Interval)) {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
}

func TestRunStopsWhenRefusedAgainWithNoResetToWaitFor(t *testing.T) {
	r := newResetRun(t, nil, nil, nil)
	cut := &usage.LimitError{Limit: usage.FiveHour, ResetsAt: r.now.Add(-time.Second)}
	r.sessions = []error{cut, cut, nil}
	r.run(EndUsage)
	if len(r.turns) != 2 {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
}

func TestRunChecksAgainAfterEachSeparateCut(t *testing.T) {
	r := newResetRun(t, nil, nil, nil, nil)
	cut := &usage.LimitError{Limit: usage.FiveHour, ResetsAt: r.now.Add(-time.Second)}
	r.sessions = []error{cut, nil, cut, nil}
	r.run(EndLimit)
	if len(r.turns) != 4 {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
}

func TestRunLearnsTheResetFromUsageWhenTheSessionGaveNone(t *testing.T) {
	r := newResetRun(t, nil, nil)
	start := r.now
	r.sessions = []error{&usage.LimitError{}, nil}
	r.onWait = func() error {
		if len(r.waits) == 1 {
			r.reading = r.window(100, time.Hour, 20, 48*time.Hour)
		}
		return nil
	}
	r.run(EndLimit)
	want := start.Add(usage.Interval + time.Hour)
	if len(r.turns) != 2 || len(r.waits) < 2 || !r.waits[1].Equal(want) {
		t.Fatalf("%d iterations, waited until %v", len(r.turns), r.waits)
	}
}

func TestRunStopsWhenNothingSaysWhenTheLimitResets(t *testing.T) {
	for name, readErr := range map[string]error{"unreadable": errors.New("nope"), "no full window": nil} {
		t.Run(name, func(t *testing.T) {
			r := newResetRun(t, &usage.LimitError{}, nil)
			r.readErr = readErr
			result := r.run(EndUsage)
			if len(r.turns) != 1 || !strings.HasPrefix(result.String(), "BLOCKED") {
				t.Fatalf("%d iterations; %s", len(r.turns), result)
			}
		})
	}
}

func TestRunInterruptedWhileWaitingForAReset(t *testing.T) {
	r := newResetRun(t, nil)
	r.reading = r.window(100, time.Hour, 20, 48*time.Hour)
	r.onWait = func() error { return context.Canceled }
	r.run(EndInterrupted)
	if len(r.turns) != 0 || len(r.resets()) != 1 {
		t.Fatalf("%d iterations, recorded %+v", len(r.turns), r.resets())
	}
}

func TestLimitedIterationIsNotAnAttempt(t *testing.T) {
	var h history
	h.add(Record{Worked: "T1", Outcome: Progress})
	h.add(Record{Worked: "T1", Outcome: Limited, Usage: &usage.Measurement{LimitReached: true}})
	if got := h.tasks["T1"].attempts; got != 1 {
		t.Fatalf("%d attempts", got)
	}
}

func TestWaitUntilFollowsTheWallClock(t *testing.T) {
	// The clock jumps a day between checks, as it does over a suspend.
	start := time.Now()
	calls := 0
	now := func() time.Time {
		calls++
		if calls == 1 {
			return start
		}
		return start.Add(25 * time.Hour)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := waitUntil(ctx, start.Add(24*time.Hour), now, time.Millisecond); err != nil || calls != 2 {
		t.Fatalf("%v after %d checks", err, calls)
	}
}
