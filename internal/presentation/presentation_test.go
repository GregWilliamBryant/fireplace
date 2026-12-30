package presentation

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

func TestRapidReadsConsolidateIntoOneBox(t *testing.T) {
	s := newScene(false)
	reads(s, 30)
	view := s.view()
	if got := strings.Count(view, "Reading"); got != 1 {
		t.Fatalf("want one Reading box, got %d:\n%s", got, view)
	}
	if !strings.Contains(view, "30 calls · 30 files") {
		t.Fatalf("want consolidated counts:\n%s", view)
	}
	if !strings.Contains(view, "file29.go") || strings.Contains(view, "file3.go") {
		t.Fatalf("want only the current file shown:\n%s", view)
	}
}

func TestStreamedTextUpdatesTheSameMessage(t *testing.T) {
	s := newScene(false)
	s.emit(event.TextDelta{Text: "Looking at "})
	first := s.view()
	s.emit(event.TextDelta{Text: "the config"})
	second := s.view()
	if strings.Contains(first, "the config") || !strings.Contains(second, "Looking at the config") {
		t.Fatalf("message should grow in place:\n%s\n---\n%s", first, second)
	}
	if strings.Count(second, "Looking") != 1 {
		t.Fatalf("message should appear once:\n%s", second)
	}
}

func TestLongRunningCommandStaysActive(t *testing.T) {
	s := newScene(false)
	s.call("b", "Bash", "command", "go test ./...")
	s.wait(5 * time.Minute)
	view := s.view()
	for _, want := range []string{"Running `go test ./...`", "5m00s", "go test ./..."} {
		if !strings.Contains(view, want) {
			t.Fatalf("want %q:\n%s", want, view)
		}
	}
	s.returns("b", "ok  pkg\nok  other\nPASS", false)
	if view := s.view(); !strings.Contains(view, "PASS") || !strings.Contains(view, "Ran `go test ./...`") {
		t.Fatalf("want outcome after return:\n%s", view)
	}
}

func TestPreviousActivityRollsUpOnTransitionAfterMinimumVisibility(t *testing.T) {
	s := newScene(false)
	s.call("r", "Read", "file_path", "investigated.go")
	s.returns("r", "x", false)
	s.wait(200 * time.Millisecond)
	s.call("e", "Edit", "file_path", "implemented.go")

	if view := s.view(); strings.Count(view, "investigated.go") < 2 {
		t.Fatalf("finished box must stay visible for the minimum duration:\n%s", view)
	}
	s.wait(2 * time.Second)
	view := s.view()
	if strings.Count(view, "investigated.go") != 1 || !strings.Contains(view, "implemented.go") {
		t.Fatalf("read should have rolled up, edit should be active:\n%s", view)
	}
	if !strings.Contains(view, "✓ Read investigated.go") || !strings.Contains(view, "1 file") {
		t.Fatalf("rolled summary missing:\n%s", view)
	}
}

func TestLatestActivityStaysOpenWithoutSuccessor(t *testing.T) {
	s := newScene(false)
	s.call("b", "Bash", "command", "make build")
	s.returns("b", "built", false)
	s.wait(time.Second)
	if !strings.Contains(s.view(), "built") {
		t.Fatalf("outcome should still be visible:\n%s", s.view())
	}
	s.wait(time.Hour)
	if !strings.Contains(s.view(), "built") {
		t.Fatalf("latest outcome should stay open until the next action:\n%s", s.view())
	}
	s.call("r", "Read", "file_path", "a.go")
	s.wait(2 * time.Second)
	if strings.Contains(s.view(), "built") {
		t.Fatalf("outcome should roll up once the next action appears:\n%s", s.view())
	}
}

func TestFailuresStayVisibleAfterRollup(t *testing.T) {
	s := newScene(false)
	s.call("r", "Read", "file_path", "missing.go")
	s.returns("r", "no such file or directory", true)
	s.wait(time.Minute)
	view := s.view()
	if !strings.Contains(view, "✗") || !strings.Contains(view, "no such file") || !strings.Contains(view, "1 failed") {
		t.Fatalf("failure must remain prominent:\n%s", view)
	}
}

func TestAnswerStaysExpandedUntilNextPrompt(t *testing.T) {
	s := newScene(true)
	s.emit(event.TextDelta{Text: "The answer is forty-two."}, event.MessageEnded{}, event.Completed{Cost: 0.01, Turns: 1})
	s.wait(time.Hour)
	if view := s.view(); !strings.Contains(view, "The answer is forty-two.") || !strings.Contains(view, "Done") {
		t.Fatalf("answer should remain:\n%s", view)
	}
}

func TestContextMeterShowsOccupancyAndCompaction(t *testing.T) {
	s := newScene(false)
	s.emit(event.ContextUsed{Tokens: event.Tokens{Input: 400_000, CacheRead: 100_000}}, event.Completed{Window: 1_000_000, Cost: 0.1, Turns: 1})
	s.emit(event.Compacted{Before: 500_000})
	view := s.view()
	for _, want := range []string{"50%", "500.0k/1.0M", "hit 20%", "█", "░", "compacted", "$0.1000"} {
		if !strings.Contains(view, want) {
			t.Fatalf("want %q:\n%s", want, view)
		}
	}
}

func TestMeterWaitsForUsageAndShowsNoZeros(t *testing.T) {
	s := newScene(false)
	s.emit(event.StatusChanged{State: "requesting"})
	if view := s.view(); !strings.Contains(view, "waiting for usage") || strings.Contains(view, "hit 0%") {
		t.Fatalf("want waiting state:\n%s", view)
	}
}

func TestMeterSeparatesCacheStatesByGlyph(t *testing.T) {
	row := meterRow(activity.Session{Context: 100, Window: 200, Cache: activity.Cache{Read: 50, Write: 25, Uncached: 25}}, 120)
	if !strings.Contains(row, "██") || !strings.Contains(row, "▒") || !strings.Contains(row, "░") || !strings.Contains(row, "hit 50%") {
		t.Fatalf("want three glyphs:\n%s", row)
	}
	narrow := meterRow(activity.Session{Context: 100, Window: 200, Cache: activity.Cache{Read: 50, Write: 25, Uncached: 25}}, 30)
	if strings.ContainsAny(narrow, "█▒░") || !strings.Contains(narrow, "50%") || !strings.Contains(narrow, "hit 50%") {
		t.Fatalf("want text only when narrow:\n%s", narrow)
	}
}

func TestContextWindowUnknownShowsTokensOnly(t *testing.T) {
	s := newScene(false)
	s.emit(event.ContextUsed{Tokens: event.Tokens{Input: 21_000}})
	view := s.view()
	if !strings.Contains(view, "21.0k tokens") || strings.Contains(view, "█") {
		t.Fatalf("must not invent a window:\n%s", view)
	}
}

func TestInspectingHistoryDoesNotMoveWhileEventsArrive(t *testing.T) {
	s := newScene(false)
	s.resize(80, 14)
	for i := 0; i < 20; i++ {
		s.emit(event.TextDelta{Text: "note"}, event.MessageEnded{})
		reads(s, 1)
		s.call("b", "Bash", "command", "step")
		s.returns("b", "out", false)
	}
	s.wait(time.Minute)
	s.press(tea.KeyUp, tea.KeyUp, tea.KeyUp, tea.KeyUp)
	cursor, offset := s.m.cursor, s.m.offset
	before := s.view()

	s.emit(event.TextDelta{Text: "fresh arrival"})
	s.wait(time.Second)
	after := s.view()

	if s.m.cursor != cursor || s.m.offset != offset {
		t.Fatal("selection must not move")
	}
	if strings.Contains(after, "fresh arrival") {
		t.Fatalf("live output must not steal the viewport:\n%s", after)
	}
	if !strings.Contains(after, "new below") || strings.Count(before, "\n") != strings.Count(after, "\n") {
		t.Fatalf("want stable frame with new-activity hint:\n%s", after)
	}
	s.press(tea.KeyEsc)
	if s.m.cursor != following || !strings.Contains(s.view(), "fresh arrival") {
		t.Fatalf("esc should return to the live view:\n%s", s.view())
	}
}

func TestEnterExpandsAndRawShowsInput(t *testing.T) {
	s := newScene(false)
	s.call("r", "Read", "file_path", "alpha.go")
	s.returns("r", "line one\nline two", false)
	s.wait(time.Minute)
	if strings.Contains(s.view(), "↳") {
		t.Fatalf("details should be hidden by default:\n%s", s.view())
	}
	s.press(tea.KeyUp, tea.KeyEnter)
	if view := s.view(); !strings.Contains(view, "▸ Read alpha.go") || !strings.Contains(view, "↳ line one (+1 lines)") {
		t.Fatalf("want call details:\n%s", view)
	}
	s.press(tea.KeyCtrlD)
	if view := s.view(); !strings.Contains(view, `"file_path"`) || !strings.Contains(view, "line two") {
		t.Fatalf("want raw input and output:\n%s", view)
	}
	s.press(tea.KeyEnter)
	if strings.Contains(s.view(), "↳") {
		t.Fatal("enter should collapse again")
	}
}

func TestLayoutNeverOverflowsAtAnySize(t *testing.T) {
	s := newScene(true)
	s.emit(event.StatusChanged{State: "requesting"}, event.ContextUsed{Tokens: event.Tokens{Input: 300_000}})
	s.emit(event.TextDelta{Text: "A fairly long line of narration that must wrap rather than overflow the pane"}, event.MessageEnded{})
	reads(s, 5)
	s.call("b", "Bash", "command", "go test ./... -run 'SomethingQuiteLong' -v -count=1 -race -timeout 10m")
	s.returns("b", "FAIL: something went quite wrong in this particular test run", true)
	s.emit(event.Completed{Window: 1_000_000, Cost: 0.5, Turns: 3, Denied: []string{"Write"}, Structured: []byte(`{"summary":"` + strings.Repeat("word ", 40) + `"}`)})
	s.press(tea.KeyUp, tea.KeyEnter)

	for width := 8; width <= 120; width += 7 {
		for height := 6; height <= 40; height += 5 {
			s.resize(width, height)
			view := s.view()
			if w := widest(view); w > max(width, minWidth) {
				t.Fatalf("%dx%d: line of width %d overflows:\n%s", width, height, w, view)
			}
			if r := rows(view); r > height {
				t.Fatalf("%dx%d: %d rows overflow:\n%s", width, height, r, view)
			}
		}
	}
}

func TestPhaseTable(t *testing.T) {
	p := Pacing{MinVisible: time.Second}.withDefaults()
	now := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	finished := func(ago time.Duration) activity.Activity {
		return activity.Activity{Kind: activity.Execute, Finished: now.Add(-ago)}
	}
	running := activity.Activity{Kind: activity.Message, Open: true}
	pinned := finished(time.Hour)
	pinned.Pinned = true

	cases := []struct {
		name       string
		a          activity.Activity
		superseded bool
		want       phase
	}{
		{"running", running, true, live},
		{"fresh, superseded", finished(200 * time.Millisecond), true, settled},
		{"past minimum, superseded", finished(2 * time.Second), true, rolled},
		{"past minimum, current", finished(2 * time.Second), false, settled},
		{"long past, current stays open", finished(time.Hour), false, settled},
		{"pinned never rolls", pinned, true, settled},
	}
	for _, c := range cases {
		if got := phaseOf(c.a, c.superseded, now, p); got != c.want {
			t.Errorf("%s: want %v, got %v", c.name, c.want, got)
		}
	}
}

func TestTranscriptRollsUpHistoryAndKeepsTheAnswer(t *testing.T) {
	s := newScene(false)
	reads(s, 4)
	s.emit(event.Completed{Cost: 0.01, Turns: 2, Structured: []byte(`{"summary":"all good"}`)})
	out := s.m.transcript()
	if !strings.Contains(out, "Read") || !strings.Contains(out, "all good") || strings.Contains(out, "file0.go") {
		t.Fatalf("transcript should be compact with the answer expanded:\n%s", out)
	}
}

func TestBurstOfToolsDoesNotFlickerBetweenCalls(t *testing.T) {
	s := newScene(false)
	for i := 0; i < 5; i++ {
		s.call("r", "Read", "file_path", "a.go")
		s.returns("r", "x", false)
		s.wait(100 * time.Millisecond)
		if view := s.view(); strings.Contains(view, "✓ Read") || !strings.Contains(view, "Reading") {
			t.Fatalf("iteration %d: box should keep its active look during a burst:\n%s", i, view)
		}
	}
	s.wait(2 * time.Second)
	if view := s.view(); !strings.Contains(view, "✓ Read") {
		t.Fatalf("box should settle once the burst ends:\n%s", view)
	}
}
