package loop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"fireplace/internal/usage"
)

var errResetUnknown = errors.New("a usage limit was reached and fp cannot tell when it resets")

// ready holds the run until its next iteration may start: for the reset of a
// limit that is reached, and then for pacing. hit is the limit that cut off the
// last iteration, nil if none did. It returns ctx's error if interrupted, or
// errResetUnknown.
func (e Engine) ready(ctx context.Context, done int, anchor time.Time, hit *usage.LimitError, stale *int, warn func(error)) error {
	if e.Pacer == nil {
		if hit != nil {
			return errResetUnknown
		}
		return nil
	}
	if err := e.awaitReset(ctx, done+1, hit, stale, warn); err != nil || done == 0 {
		return err
	}
	if err := e.hold(ctx, done+1, done, anchor, warn); err != nil {
		return err
	}
	// Other sessions may have filled a window during the delay.
	return e.awaitReset(ctx, done+1, nil, stale, warn)
}

// reached is the full window that resets last after at, if any is full.
func reached(r usage.Reading, at time.Time) (limit string, until time.Time) {
	for _, w := range []struct {
		limit string
		usage.Window
	}{{usage.FiveHour, r.FiveHour}, {usage.Weekly, r.Weekly}} {
		if w.Used != nil && *w.Used >= 100 && w.ResetsAt.After(at) && w.ResetsAt.After(until) {
			limit, until = w.limit, w.ResetsAt
		}
	}
	return limit, until
}

// awaitReset waits until no limit is known to be reached, however far away that
// is, reading usage again after each wait for a newly reported reset.
func (e Engine) awaitReset(ctx context.Context, iteration int, hit *usage.LimitError, stale *int, warn func(error)) error {
	var started time.Time
	defer func() {
		if started.IsZero() {
			return
		}
		record := PauseRecord{Spec: e.Spec.Name, Iteration: iteration, Kind: "reset", Started: started.UTC(), Ended: e.Pacer.Now().UTC()}
		if err := appendPause(e.Spec.Root, record); err != nil {
			warn(fmt.Errorf("the wait could not be recorded: %w", err))
		}
	}()
	polled := false
	for {
		now := e.Pacer.Now()
		reading, readErr := e.Pacer.Read(ctx)
		if err := ctx.Err(); err != nil {
			return err
		}
		limit, until := reached(reading, now)
		if hit != nil && hit.ResetsAt.After(now) && hit.ResetsAt.After(until) {
			limit, until = hit.Limit, hit.ResetsAt
		}
		message := ""
		polling := false
		switch {
		case !until.IsZero():
			*stale = 0
			message = fmt.Sprintf("%s reached: waiting until %s for it to reset", limitName(limit), clock(until, now))
		case hit == nil:
			if readErr != nil {
				warn(fmt.Errorf("usage could not be read, so the loop is not paced: %w", readErr))
			}
			return nil
		case !polled:
			// The reading may predate the cut: give it time to be replaced.
			polled, polling = true, true
			until = now.Add(usage.Interval)
			message = fmt.Sprintf("%s reached: checking usage again at %s", limitName(hit.Limit), clock(until, now))
		case readErr != nil:
			return fmt.Errorf("%w: %v", errResetUnknown, readErr)
		case hit.ResetsAt.IsZero() || *stale > 0:
			return errResetUnknown
		default:
			// The reported reset has passed and no window is full. That is
			// worth one more iteration, but not one after every refusal.
			*stale++
			return nil
		}
		if started.IsZero() {
			started = now
		}
		if e.Paused != nil {
			e.Paused(message)
		}
		if err := e.Pacer.Wait(ctx, until); err != nil {
			return err
		}
		if !polling {
			hit = nil // waited out; only a new reading can say it is still reached
		}
	}
}

func limitName(limit string) string {
	switch limit {
	case usage.FiveHour:
		return "5-hour limit"
	case usage.Weekly:
		return "weekly limit"
	}
	return "usage limit"
}

// clock formats a time to continue at, with its date if that is not today's.
func clock(t, now time.Time) string {
	t, now = t.Local(), now.Local()
	if t.YearDay() == now.YearDay() && t.Year() == now.Year() {
		return t.Format("15:04")
	}
	return t.Format("Mon 2 Jan 15:04")
}
