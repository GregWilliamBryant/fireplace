package usage

import "time"

// Latest is the newest that is known of each window, whether it came from a
// reading or from a session's rate limit events.
type Latest struct {
	FiveHour, Weekly Window
	fiveAt, weekAt   time.Time
}

// With is l updated by what was reported at the given time. A window reported
// without a utilization, or older than what is held, changes nothing.
func (l Latest) With(fiveHour, weekly Window, at time.Time) Latest {
	at = at.Round(0)
	l.FiveHour, l.fiveAt = newer(l.FiveHour, l.fiveAt, fiveHour, at)
	l.Weekly, l.weekAt = newer(l.Weekly, l.weekAt, weekly, at)
	return l
}

func newer(held Window, heldAt time.Time, w Window, at time.Time) (Window, time.Time) {
	if w.Used == nil || at.Before(heldAt) {
		return held, heldAt
	}
	if w.ResetsAt.IsZero() && held.ResetsAt.After(at) {
		w.ResetsAt = held.ResetsAt
	}
	return w, at
}
