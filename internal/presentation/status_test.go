package presentation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

var sample = loop.Status{
	Spec: "demo", Task: "T2", Iteration: 3, Limit: 50, Attempts: 2,
	TaskElapsed: 250 * time.Second, SpecElapsed: 62 * time.Minute,
}

func TestHeader(t *testing.T) {
	want := "◆ demo │ T2 · iteration 3/50 · attempt 2 │ task 4m10s · spec 1h02m"
	if got := Header(sample, 0); got != want {
		t.Errorf("%q", got)
	}
	idle := loop.Status{Spec: "demo", Iteration: 1, Limit: 50}
	if got := Header(idle, 0); got != "◆ demo │ no task · iteration 1/50 │ spec 0.0s" {
		t.Errorf("%q", got)
	}
}

func TestHeaderTruncatesToOneLine(t *testing.T) {
	long := sample
	long.Spec = strings.Repeat("loop-status-", 5) + "漢字"
	for _, s := range []loop.Status{sample, long} {
		for width := 1; width <= 100; width++ {
			got := Header(s, width)
			if lipgloss.Width(got) > width || strings.Contains(got, "\n") {
				t.Fatalf("width %d: %q is %d wide", width, got, lipgloss.Width(got))
			}
		}
	}
	if got := Header(sample, 12); got != "◆ demo │ T2…" {
		t.Errorf("%q", got)
	}
}

var recorded = loop.Record{Iteration: 3, Outcome: loop.Progress, Worked: "T2", Summary: "worked"}

func toolCall(id, name, input, output string) []event.Event {
	return []event.Event{
		event.ToolCalled{ID: id, Name: name, Input: []byte(input)},
		event.ToolReturned{ID: id, Content: output},
	}
}

func TestOutputThatIsNotATerminalGetsPlainLines(t *testing.T) {
	var out bytes.Buffer
	err := ShowLoop(context.Background(), &out, nil, false, nil, func(d LoopDisplay) {
		d.Running(func(time.Time) loop.Status { return sample })
		for _, e := range toolCall("a", "Bash", `{"command":"make test"}`, "ok") {
			d.Observe(e)
		}
		d.Observe(event.TextDelta{Text: "looking \x1b[2J\x1b]0;owned\x07around"})
		d.Observe(event.MessageEnded{})
		d.Observe(event.Denied{Tool: "Bash", Target: "rm -rf /", Reason: "not allowed"})
		d.Ended(recorded, sample)
	})
	got := out.String()
	if err != nil || strings.ContainsAny(got, "\x1b\x07\r") {
		t.Fatalf("%v: %q", err, got)
	}
	header := Header(sample, 0)
	rest := got
	for _, want := range []string{header, "✓ ", "• looking [2J]0;ownedaround", "⛔ DANGER · fp denied Bash: rm -rf /", "not allowed", "iteration 3 · progress · T2 · worked", header} {
		i := strings.Index(rest, want)
		if i < 0 {
			t.Fatalf("%q is missing or out of order in:\n%s", want, got)
		}
		rest = rest[i+len(want):]
	}
}

type steppedLoop struct {
	t     *testing.T
	model loopModel
}

func newSteppedLoop(t *testing.T, width, height int) *steppedLoop {
	now := time.Unix(100, 0)
	s := &steppedLoop{t, newLoopModel(func() time.Time { return now })}
	s.step(tea.WindowSizeMsg{Width: width, Height: height})
	return s
}

func (s *steppedLoop) step(msg tea.Msg) []string {
	m, _ := s.model.Update(msg)
	s.model = m.(loopModel)
	return strings.Split(s.model.View(), "\n")
}

func (s *steppedLoop) events(events ...event.Event) {
	for _, e := range events {
		m, _ := s.model.Update(loopEventMsg{bounded(e)}) // without drawing each one
		s.model = m.(loopModel)
	}
}

func (s *steppedLoop) iteration(n int, task string) []string {
	status := loop.Status{Spec: "demo", Task: task, Iteration: n, Limit: 50}
	return s.step(watchMsg(func(time.Time) loop.Status { return status }))
}

func TestPinnedHeaderStaysAboveTheActivity(t *testing.T) {
	s := newSteppedLoop(t, 60, 6)
	s.iteration(1, "T1")
	for i := 0; i < 20; i++ {
		s.events(event.Denied{Tool: "Bash", Target: strings.Repeat("long ", 40), Reason: "no"})
	}
	rows := s.step(tickMsg{})
	if len(rows) != 6 || !strings.HasPrefix(rows[0], "fireplace") || !strings.HasPrefix(rows[1], "◆ demo │ T1") || !strings.Contains(rows[5], "earlier") {
		t.Errorf("%q", rows)
	}
}

func TestPinnedPauseSaysWhyAndUntilWhen(t *testing.T) {
	s := newSteppedLoop(t, 120, 24)
	rows := s.step(pausedMsg("pacing until 10:14: 5-hour window 50% used\x1b[2J"))
	if shown := strings.Join(rows, "\n"); !strings.Contains(shown, "pacing until 10:14: 5-hour window 50% used") || strings.Contains(shown, "\x1b[2J") {
		t.Errorf("%q", rows)
	}
}

func TestLoopActivityIsDrawnAsChatDrawsIt(t *testing.T) {
	s := newSteppedLoop(t, 80, 24)
	chat := newModel(nil, Options{}, s.model.clock)
	events := append(toolCall("a", "Read", `{"file_path":"/x/go.mod"}`, "module x"),
		event.TextDelta{Text: "Running the tests."}, event.MessageEnded{},
		event.Denied{Tool: "Bash", Target: "curl example.com", Reason: "no uploads"})
	s.events(events...)
	for _, e := range events {
		chat.timeline.Apply(e, chat.now)
	}
	if got, want := s.model.view(""), chat.feed; !reflect.DeepEqual(s.model.timeline.Activities, want.timeline.Activities) || len(got) == 0 {
		t.Fatalf("loop %+v\nchat %+v", s.model.timeline.Activities, want.timeline.Activities)
	}
	if s.model.transcript() != chat.transcript() {
		t.Errorf("loop:\n%s\nchat:\n%s", s.model.transcript(), chat.transcript())
	}
}

func TestALargeCallKeepsItsTarget(t *testing.T) {
	s := newSteppedLoop(t, 100, 40)
	input := fmt.Sprintf(`{"content":%q,"file_path":"/x/big.go"}`, strings.Repeat("x", 4*heldOutput))
	s.events(toolCall("a", "Write", input, "ok")...)
	call, _ := s.model.timeline.Activities[0].Latest()
	if call.Target != "/x/big.go" || call.Path != "/x/big.go" || len(call.Input) > 2*heldOutput {
		t.Errorf("target %q, path %q, %d bytes of input", call.Target, call.Path, len(call.Input))
	}
}

func TestIterationsAreDividedAndKept(t *testing.T) {
	s := newSteppedLoop(t, 100, 40)
	s.iteration(1, "")
	s.events(toolCall("a", "Bash", `{"command":"make"}`, "ok")...)
	s.step(endedMsg{loop.Record{Iteration: 1, Outcome: loop.Progress, Worked: "T1", Summary: "built"}, sample})
	s.iteration(2, "T2")
	s.events(event.ToolCalled{ID: "b", Name: "Bash", Input: []byte(`{"command":"make test"}`)})
	s.step(endedMsg{loop.Record{Iteration: 2, Outcome: loop.Failed, Worked: "T2", Error: "claude exploded"}, sample})
	view := s.model.transcript()
	rest := view
	for _, want := range []string{"iteration 1 · T1", "iteration 1 · progress · T1 · built", "iteration 2 · T2", "iteration 2 · failed · T2 · claude exploded"} {
		i := strings.Index(rest, want)
		if i < 0 {
			t.Fatalf("%q is missing or out of order in:\n%s", want, view)
		}
		rest = rest[i+len(want):]
	}
	for _, a := range s.model.timeline.Activities {
		if a.Running() {
			t.Errorf("still running after its iteration ended: %+v", a)
		}
	}
}

func TestRollupsAreSelectedAndExpandedDuringALoop(t *testing.T) {
	s := newSteppedLoop(t, 100, 40)
	s.iteration(1, "T1")
	s.events(toolCall("a", "Bash", `{"command":"make"}`, "compiled everything")...)
	s.step(tea.KeyMsg{Type: tea.KeyUp})
	selected := s.model.timeline.Activities[s.model.cursor].ID
	s.events(event.TextDelta{Text: "more"}, event.MessageEnded{})
	if s.model.timeline.Activities[s.model.cursor].ID != selected {
		t.Fatal("new events moved the selection")
	}
	s.step(tea.KeyMsg{Type: tea.KeyEnter})
	if !s.model.expanded[selected] {
		t.Error("enter did not expand")
	}
	s.step(tea.KeyMsg{Type: tea.KeyCtrlD})
	if !s.model.raw[selected] || !strings.Contains(s.model.View(), `{"command":"make"}`) {
		t.Error("ctrl+d did not show the raw call")
	}
	s.step(tea.KeyMsg{Type: tea.KeyEnter})
	if s.model.expanded[selected] || s.model.raw[selected] {
		t.Error("enter did not collapse")
	}
	s.step(tea.KeyMsg{Type: tea.KeyEsc})
	if s.model.cursor != following {
		t.Error("esc did not resume following")
	}
	for _, key := range []tea.KeyType{tea.KeyEsc, tea.KeyCtrlC} {
		if _, cmd := s.model.Update(tea.KeyMsg{Type: key}); cmd != nil {
			t.Errorf("%v did something to a following loop", key)
		}
	}
}

func TestFiftyIterationsHoldABoundedAmount(t *testing.T) {
	s := newSteppedLoop(t, 80, 10)
	big := strings.Repeat("x", 12<<10)
	for n := 1; n <= 50; n++ {
		s.iteration(n, "T1")
		for i := 0; i < 15; i++ {
			id := fmt.Sprint(n, "-", i)
			s.events(toolCall(id, "Bash", `{"command":"make"}`, big)...)
			s.events(event.Denied{Tool: "Bash", Target: big, Reason: big})
		}
		s.step(endedMsg{recorded, sample})
		size := 0
		for _, a := range s.model.timeline.Activities {
			size += sizeOf(a)
		}
		if len(s.model.timeline.Activities) > heldActivities+1 || size > heldBytes+4*heldText || len(s.model.earlier) > keptTranscript {
			t.Fatalf("iteration %d: %d activities, %d bytes, %d lines", n, len(s.model.timeline.Activities), size, len(s.model.earlier))
		}
	}
	if len(s.model.earlier)+s.model.elided == 0 {
		t.Error("nothing was kept of the activity let go")
	}
}

func TestDroppingKeepsTheSelection(t *testing.T) {
	f := newFeed(Pacing{}, time.Unix(100, 0))
	for i := 0; i < 6; i++ {
		f.timeline.Note(fmt.Sprint(i), false, f.now)
	}
	f.cursor, f.seen = 4, 6
	f = f.drop(3)
	if f.cursor != 1 || f.timeline.Activities[f.cursor].Text != "4" {
		t.Errorf("cursor %d of %+v", f.cursor, f.timeline.Activities)
	}
}

func TestHostileTextCannotDriveTheTerminal(t *testing.T) {
	const hostile = "a\x1b]0;owned\x07\x1b[2Jb\rc\u009b31m"
	s := newSteppedLoop(t, 100, 60)
	s.iteration(1, hostile)
	s.events(toolCall("a", "Bash", `{"command":"a\u001b[2Jb"}`, hostile)...)
	s.events(event.TextDelta{Text: hostile}, event.MessageEnded{},
		event.Denied{Tool: hostile, Target: hostile, Reason: hostile},
		event.Failed{Err: errors.New(hostile)},
		event.Completed{IsError: true, Result: hostile, Denied: []string{hostile}})
	s.step(endedMsg{loop.Record{Iteration: 1, Outcome: loop.Failed, Error: hostile, Disagreement: hostile}, sample})
	shown := s.model.View()
	s.step(tea.KeyMsg{Type: tea.KeyUp})
	for i := 0; i < 12; i++ {
		s.step(tea.KeyMsg{Type: tea.KeyCtrlD})
		shown += s.model.View()
		s.step(tea.KeyMsg{Type: tea.KeyUp})
	}
	shown += s.model.transcript()
	if strings.ContainsAny(shown, "\x1b\x07\r\u009b") {
		t.Errorf("%q", shown)
	}
}

func TestPinnedDisplayLeavesATranscriptWhenTheLoopEnds(t *testing.T) {
	var out bytes.Buffer
	finished := make(chan error, 1)
	go func() {
		finished <- ShowLoop(context.Background(), &out, nil, true, nil, func(d LoopDisplay) {
			d.Running(func(time.Time) loop.Status { return sample })
			d.Observe(event.Denied{Tool: "Bash", Target: "kept target", Reason: "kept reason"})
			d.Ended(recorded, sample)
		})
	}()
	select {
	case err := <-finished:
		for _, want := range []string{"kept target", "kept reason", "iteration 3 · progress · T2 · worked"} {
			if err != nil || !strings.Contains(out.String(), want) {
				t.Errorf("%v: %q is not in %q", err, want, out.String())
			}
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the display did not end with the loop")
	}
}

func TestAnIterationLineNamesWhatAReviewWas(t *testing.T) {
	line := func(r loop.Record) string { return iterationText(r) }
	base := loop.Record{Iteration: 11, Outcome: loop.Progress, Summary: "branch is one unit"}
	for name, c := range map[string]struct {
		kind    loop.Kind
		verdict loop.Verdict
		outcome loop.Outcome
		want    string
	}{
		"work":              {loop.KindWork, "", loop.Progress, "iteration 11 · progress · branch is one unit"},
		"review ok":         {loop.KindReview, loop.VerdictOK, loop.Progress, "iteration 11 · review: ok · branch is one unit"},
		"review incomplete": {loop.KindReview, loop.VerdictIncomplete, loop.Progress, "iteration 11 · review: incomplete · "},
		"fix":               {loop.KindFix, "", loop.Progress, "iteration 11 · fix · "},
		"rework done":       {loop.KindRework, "", loop.Complete, "iteration 11 · rework · "},
		"a failed review":   {loop.KindReview, "", loop.Failed, "iteration 11 · review failed · "},
	} {
		r := base
		r.Kind, r.Verdict, r.Outcome = c.kind, c.verdict, c.outcome
		if got := line(r); !strings.HasPrefix(got, c.want) {
			t.Errorf("%s: %q, want prefix %q", name, got, c.want)
		}
	}
}
