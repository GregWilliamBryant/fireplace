package loop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

// Pacer holds iterations back so that the 5-hour allowance lasts until its reset.
type Pacer struct {
	Read func(ctx context.Context) (usage.Reading, error)
	Now  func() time.Time
	// Wait blocks until the wall clock reaches until, or returns ctx's error.
	Wait func(ctx context.Context, until time.Time) error
}

// Pause is a delay before an iteration, and what it was calculated from.
type Pause struct {
	Until      time.Time
	Used       float64 // percentage of the 5-hour window
	ResetsAt   time.Time
	Prediction Prediction
}

func (p Pause) String() string {
	from := map[Basis]string{
		FromSpec:    "of this spec",
		FromHistory: "of all specs",
		FromWindow:  "in this window",
	}[p.Prediction.Basis]
	return fmt.Sprintf("pacing until %s: 5-hour window %.0f%% used, resets %s; %.1f points and %s an iteration from %d %s; %d expected",
		p.Until.Local().Format("15:04"), p.Used, p.ResetsAt.Local().Format("15:04"),
		p.Prediction.Usage, p.Prediction.Duration.Round(time.Second), p.Prediction.Samples, from, p.Prediction.Remaining)
}

// delay is how long after the last iteration ended the next should start, for
// the predicted exhaustion of the allowance to be no earlier than its reset.
func delay(p Prediction, used float64, untilReset time.Duration) time.Duration {
	if p.Basis == NoBasis || p.Usage <= 0 || p.Duration <= 0 || untilReset <= 0 {
		return 0
	}
	allowance := max(100-used, 0)
	beforeReset := min(float64(p.Remaining), float64(untilReset)/float64(p.Duration))
	if beforeReset*p.Usage <= allowance {
		return 0
	}
	fits := allowance / p.Usage
	working := time.Duration(fits * float64(p.Duration))
	if fits < 1 {
		return max(untilReset-working, 0)
	}
	return max(time.Duration(float64(untilReset)/fits)-p.Duration, 0)
}

// pause is the delay still to be served before an iteration, or nil. anchor is
// when the last iteration ended. Because the delay is measured from there, one
// that has expired is not imposed again unless usage has moved meanwhile.
func pause(p Prediction, now usage.Reading, anchor, at time.Time) *Pause {
	window := now.FiveHour
	if window.Used == nil || window.ResetsAt.IsZero() || !window.ResetsAt.After(at) {
		return nil
	}
	until := anchor.Add(delay(p, *window.Used, window.ResetsAt.Sub(anchor)))
	if !until.After(at) {
		return nil
	}
	return &Pause{Until: until, Used: *window.Used, ResetsAt: window.ResetsAt, Prediction: p}
}

// PauseRecord is time a run spent not working. It is kept apart from the
// iteration log, whose every line is an attempt.
type PauseRecord struct {
	Spec      string    `json:"spec"`
	Iteration int       `json:"iteration"` // the iteration that was held back
	Kind      string    `json:"kind"`
	Started   time.Time `json:"started"`
	Ended     time.Time `json:"ended"`
}

// PausePath is where a repository's delays are recorded.
func PausePath(root string) string { return filepath.Join(toolDir(root), "pauses.jsonl") }

func appendPause(root string, r PauseRecord) error {
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(toolDir(root), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(PausePath(root), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// WaitUntil waits for the wall clock to reach until. It checks as it goes, as a
// timer does not advance while the machine is suspended.
func WaitUntil(ctx context.Context, until time.Time) error {
	return waitUntil(ctx, until, time.Now, 5*time.Second)
}

func waitUntil(ctx context.Context, until time.Time, now func() time.Time, check time.Duration) error {
	for {
		left := until.Sub(now().Round(0))
		if left <= 0 {
			return ctx.Err()
		}
		timer := time.NewTimer(min(left, check))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// hold delays the next iteration for as long as pacing calls for, recalculating
// each time a delay expires. It returns ctx's error if interrupted.
func (e Engine) hold(ctx context.Context, iteration, done int, anchor time.Time, warn func(error)) error {
	if e.Pacer == nil {
		return nil
	}
	var started time.Time
	var waitErr error
	for waitErr == nil {
		reading, err := e.Pacer.Read(ctx)
		if ctx.Err() != nil {
			waitErr = ctx.Err()
			break
		}
		if err != nil {
			warn(fmt.Errorf("usage could not be read, so the loop is not paced: %w", err))
			break
		}
		if reading.FiveHour.Used == nil || reading.FiveHour.ResetsAt.IsZero() {
			warn(fmt.Errorf("usage was reported without the 5-hour window, so the loop is not paced"))
			break
		}
		if _, until := reached(reading, e.Pacer.Now()); !until.IsZero() {
			break // a full window is waited out, not paced
		}
		records, err := ReadRecords(e.Spec.Root)
		if err != nil {
			warn(fmt.Errorf("the iteration log could not be read, so the loop is not paced: %w", err))
			break
		}
		doc, _ := e.Spec.Read()
		now := e.Pacer.Now()
		next := pause(Predict(records, e.Spec.Name, doc, e.Limit-done, reading), reading, anchor, now)
		if next == nil {
			break
		}
		if started.IsZero() {
			started = now
		}
		if e.Paused != nil {
			e.Paused(next.String())
		}
		waitErr = e.Pacer.Wait(ctx, next.Until)
	}
	if !started.IsZero() {
		record := PauseRecord{Spec: e.Spec.Name, Iteration: iteration, Kind: "pace", Started: started.UTC(), Ended: e.Pacer.Now().UTC()}
		if err := appendPause(e.Spec.Root, record); err != nil {
			warn(fmt.Errorf("the delay could not be recorded: %w", err))
		}
	}
	return waitErr
}
