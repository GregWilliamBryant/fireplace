package presentation

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

func commandScene(specs SpecSource) *scene {
	s := &scene{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	s.m = newModel(silentConversation{}, Options{Interactive: true, Terminal: true, Specs: specs}, func() time.Time { return s.now })
	s.update(tea.WindowSizeMsg{Width: 80, Height: 30})
	return s
}

func (s *scene) type_(text string) {
	s.update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	s.press(tea.KeyEnter)
}

func doc(state, milestone string, markers ...string) loop.Document {
	d := loop.Document{State: state, Milestone: milestone}
	for _, m := range markers {
		d.Tasks = append(d.Tasks, loop.Task{Marker: m})
	}
	return d
}

func sampleSpecs() []loop.Listed {
	return []loop.Listed{
		{Name: "zeta", Document: doc("Todo", "M1", "[ ]")},
		{Name: "alpha", Document: doc("Todo", "M1", "[ ]", "[ ]")},
		{Name: "mid", Document: doc("In progress", "M2", "[X]", "[ ]")},
		{Name: "old", Document: doc("Complete", "M0", "[X]")},
		{Name: "broken", Unreadable: "no spec.md"},
	}
}

func TestHelpListsCommandsAndSendsNothing(t *testing.T) {
	s := commandScene(SpecSource{})
	s.type_("/HELP")
	view := s.view()
	for _, want := range []string{"/help", "/specs", "list the specs"} {
		if !strings.Contains(view, want) {
			t.Fatalf("want %q:\n%s", want, view)
		}
	}
	if s.m.busy {
		t.Fatal("a command is not sent to Claude")
	}
}

func TestUnknownCommandNamesTheRegistered(t *testing.T) {
	s := commandScene(SpecSource{})
	s.type_("/nope")
	if view := s.view(); !strings.Contains(view, "unknown command /nope") || !strings.Contains(view, "/help, /specs") || s.m.busy {
		t.Fatalf("view:\n%s", view)
	}
}

func TestCommandsNeedATerminal(t *testing.T) {
	s := newScene(true)
	s.type_("/help")
	if !s.m.busy {
		t.Fatal("without a terminal the line goes to Claude")
	}
}

func TestHandlerFailureIsShownAndSessionContinues(t *testing.T) {
	s := commandScene(SpecSource{List: func() ([]loop.Listed, error) { return nil, errors.New("boom") }, Start: nil})
	s.type_("/specs")
	s.m.specs.Start = func(context.Context, string) error { return nil }
	s.type_("/specs")
	if view := s.view(); !strings.Contains(view, "/specs failed: boom") || s.m.over != nil {
		t.Fatalf("view:\n%s", view)
	}
}

func TestSpecsMenuGroupsOrdersAndCancels(t *testing.T) {
	s := commandScene(SpecSource{
		List:  func() ([]loop.Listed, error) { return sampleSpecs(), nil },
		Start: func(context.Context, string) error { return nil },
	})
	s.type_("/specs")
	view := s.view()
	order := []string{"Todo (2)", "alpha", "zeta", "In progress (1)", "mid", "Complete (1)", "old", "Unreadable (1)", "broken", "unreadable: no spec.md"}
	at := 0
	for _, want := range order {
		i := strings.Index(view[at:], want)
		if i < 0 {
			t.Fatalf("want %q after offset %d:\n%s", want, at, view)
		}
		at += i
	}
	if !strings.Contains(view, "▸ ") {
		t.Fatalf("selected spec is marked:\n%s", view)
	}
	s.press(tea.KeyEsc)
	if s.m.over != nil || s.m.busy {
		t.Fatal("esc returns to the prompt")
	}
}

func TestSpecsMenuEmptyGroupsKeepDividers(t *testing.T) {
	s := commandScene(SpecSource{List: func() ([]loop.Listed, error) { return nil, nil }, Start: func(context.Context, string) error { return nil }})
	s.type_("/specs")
	view := s.view()
	for _, want := range []string{"Todo (0)", "In progress (0)", "Complete (0)"} {
		if !strings.Contains(view, want) {
			t.Fatalf("want %q:\n%s", want, view)
		}
	}
	s.press(tea.KeyEnter) // nothing to start
}

func TestSpecsMenuSelectionSkipsUnreadableAndScrolls(t *testing.T) {
	var many []loop.Listed
	for i := 0; i < 40; i++ {
		many = append(many, loop.Listed{Name: string(rune('a'+i/10)) + string(rune('0'+i%10)), Document: doc("Todo", "M")})
	}
	many = append(many, loop.Listed{Name: "bad", Unreadable: "x"})
	menu := newSpecMenu(many, func(name string) tea.Cmd { return func() tea.Msg { return ranMsg{name: name} } })
	menu.view(80, 10)
	for i := 0; i < 60; i++ {
		menu.update(tea.KeyMsg{Type: tea.KeyDown})
	}
	rows := menu.view(80, 10)
	if len(rows) != 10 || !strings.Contains(strings.Join(rows, "\n"), "▸ ") {
		t.Fatalf("selected spec stays visible:\n%s", strings.Join(rows, "\n"))
	}
	if got := menu.names[menu.cursor]; got != "d9" {
		t.Fatalf("selection stops at the last readable spec, got %q", got)
	}
	_, cmd := menu.update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := cmd().(ranMsg).name; got != "d9" {
		t.Fatalf("started %q", got)
	}
}

func TestRanNotesHowTheRunEnded(t *testing.T) {
	s := commandScene(SpecSource{})
	s.update(ranMsg{name: "x", err: errors.New("FAIL | stuck")})
	s.update(ranMsg{name: "y"})
	view := s.view()
	if !strings.Contains(view, "spec x: FAIL | stuck") || !strings.Contains(view, "spec y ended: Complete") {
		t.Fatalf("view:\n%s", view)
	}
}
