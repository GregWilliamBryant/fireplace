package presentation

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

func withColour(t *testing.T) {
	t.Helper()
	previous := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(previous) })
}

var backgroundCode = regexp.MustCompile(`48;2;\d+;\d+;\d+`)

func background(c lipgloss.Color) string {
	return backgroundCode.FindString(lipgloss.NewStyle().Background(c).Render("x"))
}

func TestEveryOutputTypeGetsItsOwnBox(t *testing.T) {
	withColour(t)
	s := newScene(true)
	s.m.timeline.Submit("do the thing", s.now)
	s.emit(event.ThinkingDelta{})
	s.emit(event.TextDelta{Text: "narration"}, event.MessageEnded{})
	s.call("r", "Read", "file_path", "a.go")
	s.returns("r", "x", false)
	s.call("f", "Read", "file_path", "b.go")
	s.emit(event.Compacted{Before: 5})
	s.emit(event.Completed{Cost: 0.1, Turns: 1, Structured: []byte(`{"summary":"fine"}`)})
	view := s.view()

	for name, sk := range map[string]skin{"prompt": caramel, "thinking": sand, "message": espresso, "tool": sky, "notice": honey, "summary": stone} {
		if !strings.Contains(view, background(sk.bg)) {
			t.Errorf("%s box (%s) missing from view", name, sk.bg)
		}
	}
}

func TestFailedToolsTurnTheirBoxRose(t *testing.T) {
	withColour(t)
	s := newScene(false)
	s.call("r", "Read", "file_path", "missing.go")
	s.returns("r", "no such file", true)
	if view := s.view(); !strings.Contains(view, background(brick.bg)) || strings.Contains(view, background(sky.bg)) {
		t.Fatalf("failed tool should use the brick box:\n%s", view)
	}
}

func TestBoxesAreFilledEdgeToEdgeWithNoUnpaintedCells(t *testing.T) {
	withColour(t)
	s := newScene(false)
	s.resize(70, 30)
	s.m.timeline.Submit("a prompt long enough that it wraps onto a second line inside its box, really", s.now)
	s.emit(event.ThinkingDelta{})
	s.emit(event.TextDelta{Text: "some narration that is also long enough to wrap around inside the cream box nicely"}, event.MessageEnded{})
	s.call("b", "Bash", "command", "go test ./... -run Something -count=1")
	s.returns("b", "ok pkg 0.1s\nPASS", false)
	s.emit(event.Completed{Cost: 0.1, Turns: 1, Denied: []string{"Write"}, Structured: []byte(`{"summary":"` + strings.Repeat("word ", 30) + `","next_steps":["one","two"]}`)})
	s.wait(time.Minute)

	for _, a := range s.m.timeline.Activities {
		for i, l := range renderActivity(a, s.m.appearanceOf(indexOf(s, a)), 66) {
			if w := lipgloss.Width(l); w != 66 {
				t.Errorf("kind %d line %d is %d wide, want 66", a.Kind, i, w)
			}
			for _, chunk := range strings.Split(strings.TrimSuffix(l, "\x1b[0m"), "\x1b[0m") {
				if !strings.HasPrefix(chunk, "\x1b[") || !strings.Contains(chunk, "48;2;") {
					t.Errorf("kind %d line %d has an unpainted cell: %q", a.Kind, i, chunk)
				}
			}
		}
	}
}
