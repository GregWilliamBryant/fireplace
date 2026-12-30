package presentation

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/claude"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

const investigationPrompt = "Search for pending in internal/compose, read the files, run go vet, then explain."

func recordedSession(t *testing.T) *scene {
	return playFixture(t, "read-and-search", investigationPrompt, 1.0, nil)
}

func playFixture(t *testing.T, name, prompt string, fraction float64, snapshot func(*scene)) *scene {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", name+".jsonl"))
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
	s.m.timeline.Submit(prompt, s.now)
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

func lastActivity(s *scene) activity.Activity {
	return s.m.timeline.Activities[len(s.m.timeline.Activities)-1]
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
	if calls != 6 || toolActivities != 3 {
		t.Fatalf("want 6 calls grouped into 3 activities, got %d calls in %d", calls, toolActivities)
	}
	if last := lastActivity(s); last.Kind != activity.Result || !last.Pinned {
		t.Fatalf("session should end on a pinned result, got %+v", last)
	}
	if s.m.timeline.Session.Window == 0 {
		t.Fatal("context window should be learned from the result")
	}
}

func TestDeniedToolIsReportedInTheOutcome(t *testing.T) {
	s := playFixture(t, "permission-denied", "Deploy it.", 1.0, nil)
	for _, a := range s.m.timeline.Activities {
		for _, c := range a.Calls {
			if c.Tool == "Bash" && !c.IsError {
				t.Fatalf("denied call should be marked as an error: %+v", c)
			}
		}
	}
	last := lastActivity(s)
	if last.Kind != activity.Result || last.Failed || last.Outcome == nil || len(last.Outcome.Denied) != 1 || last.Outcome.Denied[0] != "Bash" {
		t.Fatalf("want a successful result reporting the Bash denial, got %+v", last)
	}
}

func TestPolicyDenialStaysInViewAsDanger(t *testing.T) {
	s := newScene(false)
	s.resize(100, 28)
	s.emit(event.Denied{ID: "t", Tool: "Bash", Target: "rm -rf /", Reason: "outside the repository"})
	s.wait(time.Minute)
	reads(s, 3)
	for _, want := range []string{"DANGER", "fp denied Bash: rm -rf /", "outside the repository"} {
		if view := s.view(); !strings.Contains(view, want) {
			t.Errorf("view lacks %q:\n%s", want, view)
		}
	}
}

func TestCompactionBecomesACountedNotice(t *testing.T) {
	s := playFixture(t, "compaction", "Keep going.", 1.0, nil)
	if s.m.timeline.Session.Compactions != 1 {
		t.Fatalf("want 1 compaction, got %d", s.m.timeline.Session.Compactions)
	}
	found := false
	for _, a := range s.m.timeline.Activities {
		found = found || (a.Kind == activity.Notice && strings.Contains(a.Text, "180000"))
	}
	if !found {
		t.Fatal("compaction should leave a notice naming the token count")
	}
}

func TestErrorResultIsAFailedPinnedResult(t *testing.T) {
	s := playFixture(t, "failed-result", "Refactor everything.", 1.0, nil)
	last := lastActivity(s)
	if last.Kind != activity.Result || !last.Failed || !last.Pinned || last.Text != "Reached the maximum number of turns." {
		t.Fatalf("want a failed pinned result with the error text, got %+v", last)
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
	playFixture(t, "read-and-search", investigationPrompt, 0.9, func(s *scene) {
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
