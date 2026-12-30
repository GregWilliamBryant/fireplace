package presentation

import (
	"context"
	"fmt"
	"math"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

// UsageSource reads the account's usage, normally a shared usage.Reader's Read.
type UsageSource func(context.Context) (usage.Reading, error)

// usagePoll is how often a display asks its source. The source decides how often
// that becomes a request.
const usagePoll = 10 * time.Second

type (
	usageMsg     usage.Reading
	usagePollMsg struct{}
)

// meterState is what a display knows of the plan's usage. Without a source it
// shows nothing.
type meterState struct {
	ctx    context.Context
	source UsageSource
	latest usage.Latest
}

func newMeterState(ctx context.Context, source UsageSource) meterState {
	return meterState{ctx: ctx, source: source}
}

// read asks the source, and is the command that starts or continues polling.
func (s meterState) read() tea.Cmd {
	if s.source == nil {
		return nil
	}
	return func() tea.Msg {
		// A failed read carries no windows, so it leaves what is shown alone.
		r, _ := s.source(s.ctx)
		return usageMsg(r)
	}
}

func (s meterState) read1() meterState {
	if s.source != nil {
		r, _ := s.source(s.ctx)
		s.latest = s.latest.With(r.FiveHour, r.Weekly, r.At)
	}
	return s
}

func (s meterState) observe(e event.Event, now time.Time) meterState {
	if e, ok := e.(event.RateLimit); ok {
		s.latest = s.latest.With(e.FiveHour, e.Weekly, now)
	}
	return s
}

// update handles the polling messages, and reports whether msg was one.
func (s meterState) update(msg tea.Msg) (meterState, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case usageMsg:
		s.latest = s.latest.With(msg.FiveHour, msg.Weekly, msg.At)
		return s, tea.Tick(usagePoll, func(time.Time) tea.Msg { return usagePollMsg{} }), true
	case usagePollMsg:
		return s, s.read(), true
	}
	return s, nil, false
}

func usageText(l usage.Latest, now time.Time) string {
	return windowText("5h", l.FiveHour, now) + " · " + windowText("week", l.Weekly, now)
}

func windowText(name string, w usage.Window, now time.Time) string {
	// What was used of a window that has since reset says nothing about this one.
	if w.Used == nil || !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) {
		return name + " usage unknown"
	}
	// Rounded down, so that 100% is shown only once the limit is full.
	text := fmt.Sprintf("%s %.0f%%", name, math.Floor(*w.Used))
	if w.ResetsAt.IsZero() {
		return text
	}
	at, today := w.ResetsAt.Local(), now.Local()
	layout := "Mon 15:04"
	if at.YearDay() == today.YearDay() && at.Year() == today.Year() {
		layout = "15:04"
	}
	return text + " resets " + at.Format(layout)
}
