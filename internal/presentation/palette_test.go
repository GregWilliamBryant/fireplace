package presentation

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

func luminance(c lipgloss.Color) float64 {
	var r, g, b int
	if _, err := fmt.Sscanf(string(c), "#%02x%02x%02x", &r, &g, &b); err != nil {
		panic(err)
	}
	linear := func(v int) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

func contrast(a, b lipgloss.Color) float64 {
	hi, lo := luminance(a), luminance(b)
	if lo > hi {
		hi, lo = lo, hi
	}
	return (hi + 0.05) / (lo + 0.05)
}

func TestPaletteSuitsDarkTerminalsAndStaysReadable(t *testing.T) {
	seen := map[lipgloss.Color]bool{}
	for _, sk := range boxSkins {
		if luminance(sk.bg) > 0.1 {
			t.Errorf("%s is too bright for a dark terminal (luminance %.2f)", sk.bg, luminance(sk.bg))
		}
		if c := contrast(sk.fg, sk.bg); c < 7 {
			t.Errorf("%s text contrast %.1f, want >= 7", sk.bg, c)
		}
		if c := contrast(sk.soft, sk.bg); c < 4.5 {
			t.Errorf("%s secondary text contrast %.1f, want >= 4.5", sk.bg, c)
		}
		for name, ink := range map[string]lipgloss.Color{"ok": okInk, "fail": failInk, "caution": cautionInk} {
			if c := contrast(ink, sk.bg); c < 4.5 {
				t.Errorf("%s ink on %s contrast %.1f, want >= 4.5", name, sk.bg, c)
			}
		}
		if seen[sk.bg] {
			t.Errorf("%s is used by two box types", sk.bg)
		}
		seen[sk.bg] = true
	}
}

func TestTextOutputsHaveRoomAboveAndBelow(t *testing.T) {
	s := newScene(false)
	s.emit(event.TextDelta{Text: "A paragraph.\n\nAnother paragraph."}, event.MessageEnded{})
	s.emit(event.Completed{Cost: 0.01, Turns: 1})
	for _, a := range s.m.timeline.Activities {
		if !a.Pinned || a.Kind != 2 {
			continue
		}
		lines := renderActivity(a, s.m.appearanceOf(0), 60)
		if strings.TrimSpace(lines[0]) != "" || strings.TrimSpace(lines[len(lines)-1]) != "" {
			t.Fatalf("answer box needs a blank row at each end:\n%s", strings.Join(lines, "\n"))
		}
		if !strings.Contains(strings.Join(lines, "\n"), "\n"+strings.Repeat(" ", 60)+"\n") && len(lines) < 5 {
			t.Fatalf("paragraph break should be preserved:\n%s", strings.Join(lines, "\n"))
		}
	}
}

func TestBoxesAreSeparatedButCompactHistoryStaysTight(t *testing.T) {
	s := newScene(false)
	s.m.timeline.Submit("go", s.now)
	s.call("r", "Read", "file_path", "a.go")
	s.returns("r", "x", false)
	s.call("e", "Edit", "file_path", "a.go")
	s.returns("e", "x", false)
	s.call("b", "Bash", "command", "make")
	s.returns("b", "ok", false)
	s.wait(time.Minute)

	var rowsOnly []string
	for _, l := range strings.Split(s.view(), "\n") {
		if strings.Contains(l, "✓ Read") || strings.Contains(l, "✓ Edited") || strings.Contains(l, "✓ Ran") || strings.Contains(l, "❯ go") {
			rowsOnly = append(rowsOnly, l)
		}
	}
	lines := strings.Split(s.view(), "\n")
	index := func(needle string) int {
		for i, l := range lines {
			if strings.Contains(l, needle) {
				return i
			}
		}
		return -1
	}
	if len(rowsOnly) != 4 {
		t.Fatalf("want prompt plus three rolled rows:\n%s", s.view())
	}
	if index("✓ Edited")-index("✓ Read") != 1 || index("✓ Ran")-index("✓ Edited") < 1 {
		t.Fatalf("rolled rows should be adjacent, the latest item open:\n%s", s.view())
	}
	if index("✓ Read")-index("❯ go") < 2 || strings.TrimSpace(lines[index("❯ go")+1]) != "" {
		t.Fatalf("prompt should be set apart by a blank line:\n%s", s.view())
	}
}
