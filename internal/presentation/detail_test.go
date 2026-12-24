package presentation

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func press(d detail, count int, keys ...string) detail {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		}
		d, _ = d.onKey(msg, count)
	}
	return d
}

func TestDetailOpensClosesAndCyclesPages(t *testing.T) {
	d := press(detail{}, 3, "c")
	if !d.open || d.chosen != 2 {
		t.Fatalf("c should open on the latest iteration: %+v", d)
	}
	if d = press(d, 3, "left"); d.page != 2 {
		t.Fatalf("left from first page should wrap to last: %+v", d)
	}
	if d = press(d, 3, "right"); d.page != 0 {
		t.Fatalf("right from last page should wrap to first: %+v", d)
	}
	if d = press(d, 3, "esc"); d.open {
		t.Fatal("esc should close")
	}
	if d = press(d, 3, "c", "c"); d.open {
		t.Fatal("c should close an open detail mode")
	}
}

func TestDetailKeysPassThroughWhileClosed(t *testing.T) {
	if _, handled := (detail{}).onKey(tea.KeyMsg{Type: tea.KeyLeft}, 1); handled {
		t.Fatal("closed detail mode must not take other keys")
	}
}

func TestDetailScrollsTallPage(t *testing.T) {
	body := []string{"a", "b", "c", "d", "e"}
	rows := detail{open: true, scroll: 99}.view(body, 40, 5)
	if len(rows) != 5 || rows[1] != "c" {
		t.Fatalf("scroll should clamp to the last full window: %q", rows)
	}
}
