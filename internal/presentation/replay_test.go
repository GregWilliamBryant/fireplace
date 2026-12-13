package presentation

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"fireplace/internal/activity"
	"fireplace/internal/claude"
)

func recordedSession(t *testing.T) *scene { return recordedSessionUpTo(t, 1.0, nil) }

func recordedSessionUpTo(t *testing.T, fraction float64, snapshot func(*scene)) *scene {
	t.Helper()
	file, err := os.Open("testdata/session.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	events, err := claude.Replay(file)
	if err != nil {
		t.Fatal(err)
	}
	s := newScene(false)
	s.resize(100, 28)
	s.m.timeline.Submit("Read the go files in internal/compose, grep for pending, run go vet, then explain.", s.now)
	stop := int(float64(len(events)) * fraction)
	for _, e := range events[:stop] {
		s.emit(e)
		s.wait(150 * time.Millisecond)
		if snapshot != nil {
			snapshot(s)
		}
	}
	return s
}

func TestRecordedSessionCollapsesIntoFewActivities(t *testing.T) {
	s := recordedSession(t)
	calls, toolActivities := 0, 0
	for _, a := range s.m.timeline.Activities {
		calls += len(a.Calls)
		if len(a.Calls) > 0 {
			toolActivities++
		}
	}
	if calls != 8 || toolActivities != 4 {
		t.Fatalf("want 8 recorded calls grouped into 4 activities, got %d calls in %d", calls, toolActivities)
	}
	if last := s.m.timeline.Activities[len(s.m.timeline.Activities)-1]; last.Kind != activity.Result || !last.Pinned {
		t.Fatalf("session should end on a pinned result, got %+v", last)
	}
	if s.m.timeline.Session.Window == 0 {
		t.Fatal("context window should be learned from the result")
	}
}

func TestRecordedSessionFramesStayWithinTheTerminal(t *testing.T) {
	s := recordedSession(t)
	view := s.view()
	if widest(view) > 100 || rows(view) > 28 {
		t.Fatalf("frame overflows 100x28:\n%s", view)
	}
	if os.Getenv("SHOW_FRAMES") != "" {
		fmt.Println(strings.Repeat("═", 100))
		fmt.Println(view)
		fmt.Println(strings.Repeat("═", 100))
		fmt.Println(s.m.transcript())
	}
}

func TestShowRecordedFrames(t *testing.T) {
	if os.Getenv("SHOW_FRAMES") == "" {
		t.Skip("set SHOW_FRAMES=1 to print frames")
	}
	last := ""
	recordedSessionUpTo(t, 0.9, func(s *scene) {
		signature := structure(s)
		if signature == last {
			return
		}
		last = signature
		fmt.Printf("%s  t+%s\n%s\n", strings.Repeat("─", 100), s.now.Sub(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)), s.view())
	})
}

func structure(s *scene) string {
	var b strings.Builder
	for _, a := range s.m.timeline.Activities {
		fmt.Fprintf(&b, "%d:%d:%v:%v|", a.Kind, len(a.Calls), a.Running(), s.m.appearanceOf(indexOf(s, a)).phase)
	}
	return b.String()
}

func indexOf(s *scene, a activity.Activity) int {
	for i, c := range s.m.timeline.Activities {
		if c.ID == a.ID {
			return i
		}
	}
	return 0
}
