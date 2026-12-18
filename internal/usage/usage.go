// Package usage describes the plan's usage limits, however they were learned.
package usage

import (
	"context"
	"sync"
	"time"
)

// The limits fp knows about.
const (
	FiveHour = "five_hour"
	Weekly   = "seven_day"
)

// Window is one limit's state. A nil Used or a zero ResetsAt was not reported.
type Window struct {
	Used     *float64 // percent of the limit, from 0
	ResetsAt time.Time
}

// Extra says whether the account can spend money beyond its plan.
type Extra int

const (
	ExtraUnknown Extra = iota
	ExtraDisabled
	ExtraEnabled
)

// Reading is the account's usage at one moment.
type Reading struct {
	FiveHour Window
	Weekly   Window
	Extra    Extra
	At       time.Time
}

// Interval is the least time between two requests for a reading.
const Interval = time.Minute

// Source makes one request for a reading.
type Source func(context.Context) (Reading, error)

// Reader asks its source at most once per Interval, and otherwise repeats the
// last answer, error included. Share one between everything that wants usage.
type Reader struct {
	source Source
	now    func() time.Time

	mu      sync.Mutex
	asked   time.Time
	reading Reading
	err     error
}

func NewReader(source Source, now func() time.Time) *Reader {
	return &Reader{source: source, now: now}
}

func (r *Reader) Read(ctx context.Context) (Reading, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// Round drops the monotonic reading, which stands still while the machine
	// is suspended. A clock set back reads as due.
	now := r.now().Round(0)
	if since := now.Sub(r.asked); !r.asked.IsZero() && since >= 0 && since < Interval {
		return r.reading, r.err
	}
	r.asked = now
	r.reading, r.err = r.source(ctx)
	if r.err != nil {
		r.reading = Reading{}
	} else {
		r.reading.At = now
	}
	return r.reading, r.err
}
