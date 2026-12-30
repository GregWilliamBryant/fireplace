package presentation

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

type silentConversation struct{}

func (silentConversation) Send(string) error          { return nil }
func (silentConversation) Events() <-chan event.Event { return nil }

type scene struct {
	m   model
	now time.Time
}

func newScene(interactive bool) *scene {
	s := &scene{now: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	s.m = newModel(silentConversation{}, Options{Interactive: interactive}, func() time.Time { return s.now })
	s.update(tea.WindowSizeMsg{Width: 80, Height: 30})
	return s
}

func (s *scene) update(msg tea.Msg) {
	next, _ := s.m.Update(msg)
	s.m = next.(model)
}

func (s *scene) emit(events ...event.Event) {
	for _, e := range events {
		s.update(eventMsg{e})
	}
}

func (s *scene) wait(d time.Duration) {
	s.now = s.now.Add(d)
	s.update(struct{}{})
}

func (s *scene) press(keys ...tea.KeyType) {
	for _, k := range keys {
		s.update(tea.KeyMsg{Type: k})
	}
}

func (s *scene) resize(width, height int) { s.update(tea.WindowSizeMsg{Width: width, Height: height}) }

func (s *scene) view() string { return s.m.View() }

func (s *scene) call(id, tool, key, value string) {
	input, _ := json.Marshal(map[string]string{key: value})
	s.emit(event.ToolCalled{ID: id, Name: tool, Input: input})
}

func (s *scene) returns(id, content string, failed bool) {
	s.emit(event.ToolReturned{ID: id, Content: content, IsError: failed})
}

func widest(view string) int {
	w := 0
	for _, l := range strings.Split(view, "\n") {
		w = max(w, lipgloss.Width(l))
	}
	return w
}

func rows(view string) int { return len(strings.Split(view, "\n")) }

func reads(s *scene, n int) {
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("r%d", i)
		s.call(id, "Read", "file_path", fmt.Sprintf("file%d.go", i))
		s.returns(id, "package x", false)
		s.wait(10 * time.Millisecond)
	}
}
