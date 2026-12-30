package presentation

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

func window(used float64, resets time.Time) usage.Window {
	return usage.Window{Used: &used, ResetsAt: resets}
}

func TestUsageText(t *testing.T) {
	now := time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local)
	today, later := now.Add(3*time.Hour), now.AddDate(0, 0, 4)
	for _, test := range []struct {
		name             string
		fiveHour, weekly usage.Window
		want             string
	}{
		{"both", window(42.4, today), window(17, later), "5h 42% resets 13:00 · week 17% resets Mon 10:00"},
		{"nearly full", window(99.9, today), window(100, later), "5h 99% resets 13:00 · week 100% resets Mon 10:00"},
		{"no reset", window(5, time.Time{}), usage.Window{}, "5h 5% · week usage unknown"},
		{"window over", window(80, now.Add(-time.Minute)), window(0, later), "5h usage unknown · week 0% resets Mon 10:00"},
	} {
		if got := usageText(usage.Latest{FiveHour: test.fiveHour, Weekly: test.weekly}, now); got != test.want {
			t.Errorf("%s: got %q, want %q", test.name, got, test.want)
		}
	}
}

func TestLatestKeepsTheNewestOfEachWindow(t *testing.T) {
	at := time.Unix(1000, 0)
	reset := at.Add(time.Hour)
	l := usage.Latest{}.With(window(10, reset), window(20, reset), at)
	l = l.With(window(30, time.Time{}), usage.Window{}, at.Add(time.Minute))
	if *l.FiveHour.Used != 30 || !l.FiveHour.ResetsAt.Equal(reset) || *l.Weekly.Used != 20 {
		t.Errorf("an event with one window and no reset: %+v", l)
	}
	l = l.With(window(15, reset), window(25, reset), at.Add(30*time.Second))
	if *l.FiveHour.Used != 30 || *l.Weekly.Used != 25 {
		t.Errorf("a reading older than one window's event: %+v", l)
	}
}

func readingOf(five, week float64) UsageSource {
	return func(context.Context) (usage.Reading, error) {
		reset := time.Now().Add(time.Hour)
		return usage.Reading{FiveHour: window(five, reset), Weekly: window(week, reset), At: time.Now().Add(-time.Second)}, nil
	}
}

func shows(t *testing.T, view string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(view, want) {
			t.Errorf("no %q in:\n%s", want, view)
		}
	}
}

func TestChatShowsUsageAndTakesNewerValuesFromEvents(t *testing.T) {
	var m tea.Model = newModel(silentConversation{}, Options{Interactive: true, Context: context.Background(), Usage: readingOf(42, 17)}, time.Now)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 12})
	shows(t, m.View(), "5h usage unknown · week usage unknown")
	m, next := m.Update(m.(model).meter.read()())
	if next == nil {
		t.Error("no further read is scheduled")
	}
	shows(t, m.View(), "5h 42%", "week 17%", "resets")
	m, _ = m.Update(eventMsg{event.RateLimit{FiveHour: window(61, time.Time{})}})
	shows(t, m.View(), "5h 61%", "week 17%")
	if rows := strings.Split(m.View(), "\n"); len(rows) != 12 {
		t.Errorf("the usage line was not allowed for: %d rows", len(rows))
	}
}

func TestAFailedReadLeavesWhatIsShown(t *testing.T) {
	s := newMeterState(context.Background(), func(context.Context) (usage.Reading, error) {
		return usage.Reading{}, errors.New("offline")
	})
	s.latest = s.latest.With(window(42, time.Time{}), usage.Window{}, time.Now())
	s, _, _ = s.update(s.read()())
	if s.latest.FiveHour.Used == nil || *s.latest.FiveHour.Used != 42 {
		t.Errorf("%+v", s.latest)
	}
}

func TestPinnedLoopShowsUsageAndAPauseUntilTheNextIteration(t *testing.T) {
	now := time.Now()
	m := newLoopModel(func() time.Time { return now })
	m.meter = newMeterState(context.Background(), readingOf(42, 17))
	s := &steppedLoop{t, m}
	s.step(tea.WindowSizeMsg{Width: 120, Height: 10})
	s.iteration(1, "T1")
	s.step(s.model.meter.read()())
	rows := s.step(loopEventMsg{event.RateLimit{Weekly: window(23, time.Time{})}})
	shows(t, rows[2], "5h 42%", "week 23%")

	rows = s.step(pausedMsg("5-hour limit reached: waiting until 15:04 for it to reset"))
	shows(t, rows[3], "waiting until 15:04")
	if len(rows) != 10 {
		t.Errorf("the pause line was not allowed for: %d rows", len(rows))
	}
	rows = s.step(tickMsg{})
	shows(t, rows[3], "waiting until 15:04")

	rows = s.iteration(2, "T1")
	if strings.Contains(rows[3], "waiting until") || len(rows) != 10 {
		t.Errorf("the pause outlived it:\n%s", strings.Join(rows, "\n"))
	}
}

func TestAWarningIsNotShownAsAPause(t *testing.T) {
	s := newSteppedLoop(t, 120, 10)
	s.step(warnedMsg("usage could not be read"))
	if s.model.held != "" {
		t.Errorf("held %q", s.model.held)
	}
}

func TestPlainLoopPrintsUsageAtBoundariesAndPauses(t *testing.T) {
	var out bytes.Buffer
	five := 0.0
	source := func(ctx context.Context) (usage.Reading, error) {
		five += 10
		return usage.Reading{FiveHour: usage.Window{Used: &five}, At: time.Now()}, nil
	}
	err := ShowLoop(context.Background(), &out, nil, false, source, func(d LoopDisplay) {
		d.Running(func(time.Time) loop.Status { return sample })
		d.Ended(recorded, sample)
		d.Paused("pacing until 10:14")
		d.Warned("the delay could not be recorded")
	})
	header := Header(sample, 0)
	want := strings.Join([]string{
		header, "5h 10% · week usage unknown",
		Iteration(recorded), header, "5h 20% · week usage unknown",
		"pacing until 10:14", "5h 30% · week usage unknown",
		"the delay could not be recorded", "",
	}, "\n")
	if err != nil || out.String() != want {
		t.Errorf("%v: got\n%s\nwant\n%s", err, out.String(), want)
	}
}
