package claude

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

// spend reads what a result message says the session used. modelUsage covers
// every model the session called; the top-level usage stands in without it.
func spend(line []byte) usage.Spend {
	var fields map[string]json.RawMessage
	if json.Unmarshal(line, &fields) != nil {
		return usage.Spend{}
	}
	var s usage.Spend
	var cost *float64
	if json.Unmarshal(fields["total_cost_usd"], &cost) == nil && cost != nil && *cost >= 0 {
		s.Cost = cost
	}
	var models map[string]map[string]json.RawMessage
	if json.Unmarshal(fields["modelUsage"], &models) != nil {
		models = nil
	}
	if models != nil {
		s.Models = []string{}
		for name := range models {
			s.Models = append(s.Models, name)
		}
		slices.Sort(s.Models)
	}
	if len(models) == 0 {
		var top map[string]json.RawMessage
		if json.Unmarshal(fields["usage"], &top) == nil {
			s.Input = count(top["input_tokens"])
			s.Output = count(top["output_tokens"])
			s.CacheRead = count(top["cache_read_input_tokens"])
			s.CacheWrite = count(top["cache_creation_input_tokens"])
		}
		return s
	}
	// A kind is known only if every model reported it.
	total := func(key string) *int64 {
		var sum int64
		for _, m := range models {
			n := count(m[key])
			if n == nil {
				return nil
			}
			sum += *n
		}
		return &sum
	}
	s.Input = total("inputTokens")
	s.Output = total("outputTokens")
	s.CacheRead = total("cacheReadInputTokens")
	s.CacheWrite = total("cacheCreationInputTokens")
	return s
}

func count(raw json.RawMessage) *int64 {
	var n *int64
	if json.Unmarshal(raw, &n) != nil || n == nil || *n < 0 {
		return nil
	}
	return n
}

// Meter measures what each session of a run uses, from the session's events and
// from readings of the account's usage. Pass it every event, and call Begin
// before each session.
type Meter struct {
	read func(context.Context) (usage.Reading, error)
	now  func() time.Time

	mu             sync.Mutex
	spent          usage.Spend
	limited        bool
	session        string
	fiveHour       usage.Window // as last reported by any session
	weekly         usage.Window
	fiveAt, weekAt time.Time // when they were reported
}

// NewMeter takes the readings from read, normally a shared usage.Reader's Read.
func NewMeter(read func(context.Context) (usage.Reading, error), now func() time.Time) *Meter {
	return &Meter{read: read, now: now}
}

func (m *Meter) Observe(e event.Event) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch e := e.(type) {
	case event.SessionStarted:
		m.session = e.ID
	case event.Completed:
		m.spent = e.Spend
		m.limited = m.limited || e.LimitReached
	case event.RateLimit:
		now := m.now().Round(0)
		if e.FiveHour.Used != nil {
			m.fiveHour, m.fiveAt = e.FiveHour, now
		}
		if e.Weekly.Used != nil {
			m.weekly, m.weekAt = e.Weekly, now
		}
	}
}

// Begin starts measuring a session. The function it returns is called once the
// session is over, however it ended, and gives what was measured.
func (m *Meter) Begin(ctx context.Context) func(context.Context) usage.Measurement {
	reading, err := m.read(ctx)
	started := m.now().Round(0)

	m.mu.Lock()
	m.spent, m.limited, m.session = usage.Spend{}, false, ""
	// What a session has said since the reading was taken is newer than it.
	before := func(read, said usage.Window, saidAt time.Time) usage.Point {
		w := read
		if err != nil || read.Used == nil || saidAt.After(reading.At) {
			w = said
		}
		if !w.ResetsAt.IsZero() && !w.ResetsAt.After(started) {
			return usage.Point{} // that window is over
		}
		return point(w)
	}
	var out usage.Measurement
	out.FiveHour.Before = before(reading.FiveHour, m.fiveHour, m.fiveAt)
	out.Weekly.Before = before(reading.Weekly, m.weekly, m.weekAt)
	m.fiveAt, m.weekAt = time.Time{}, time.Time{}
	m.fiveHour, m.weekly = usage.Window{}, usage.Window{}
	m.mu.Unlock()

	return func(ctx context.Context) usage.Measurement {
		var late usage.Reading
		m.mu.Lock()
		missing := m.fiveAt.IsZero() || m.weekAt.IsZero()
		m.mu.Unlock()
		// An interrupted run does not wait for a reading.
		if missing && ctx.Err() == nil {
			if r, err := m.read(ctx); err == nil && r.At.After(started) {
				late = r
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		out.Spend, out.LimitReached, out.Session = m.spent, m.limited, m.session
		out.FiveHour.After, out.Weekly.After = point(late.FiveHour), point(late.Weekly)
		if !m.fiveAt.IsZero() {
			out.FiveHour.After = point(m.fiveHour)
		}
		if !m.weekAt.IsZero() {
			out.Weekly.After = point(m.weekly)
		}
		return out
	}
}

func point(w usage.Window) usage.Point {
	p := usage.Point{Used: w.Used}
	if !w.ResetsAt.IsZero() {
		at := w.ResetsAt.UTC()
		p.ResetsAt = &at
	}
	return p
}
