package presentation

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// detailPages are the pages of detail mode, in the order the arrow keys cycle.
var detailPages = []string{"iteration table", "context map", "iteration comparison"}

// detail is detail mode over the iterations of a loop: whether it is open, the
// page shown, the iteration the context map and comparison show, and how far
// the page is scrolled.
type detail struct {
	open   bool
	page   int
	chosen int // index into the recorded iterations
	scroll int
}

// onKey handles key in detail mode, and reports whether it was one. count is
// the number of recorded iterations. Keys not listed are left to the caller.
func (d detail) onKey(key tea.KeyMsg, count int) (detail, bool) {
	if !d.open {
		if key.String() == "c" {
			d.open = true
			d.chosen = max(count-1, 0)
			return d, true
		}
		return d, false
	}
	switch key.String() {
	case "c", "esc":
		d.open, d.scroll = false, 0
	case "right":
		d.page, d.scroll = (d.page+1)%len(detailPages), 0
	case "left":
		d.page, d.scroll = (d.page+len(detailPages)-1)%len(detailPages), 0
	case "up":
		d.chosen = max(d.chosen-1, 0)
	case "down":
		d.chosen = max(min(d.chosen+1, count-1), 0)
	case "pgup":
		d.scroll = max(d.scroll-1, 0)
	case "pgdown":
		d.scroll++
	}
	return d, true // the loop runs on, and detail mode takes every key
}

const detailKeys = "←→ page · ↑↓ iteration · PgUp/PgDn scroll · c/esc close"

// view is the detail page within height lines, scrolled, with its title and keys.
func (d detail) view(body []string, width, height int) []string {
	title := fmt.Sprintf("detail · %s (%d/%d)", detailPages[d.page], d.page+1, len(detailPages))
	room := max(height-2, 1)
	d.scroll = min(d.scroll, max(len(body)-room, 0))
	body = body[d.scroll:min(d.scroll+room, len(body))]
	rows := append([]string{lipgloss.NewStyle().Foreground(accent).Render(fit(title, width))}, body...)
	return append(rows, mutedStyle.Render(fit(detailKeys, width)))
}

// body is the page's lines for the recorded iterations.
func (d detail) body(records []loop.Record, width int) []string {
	if len(records) == 0 {
		return []string{"no iterations recorded yet"}
	}
	if d.page == 0 {
		return iterationTable(records, d.chosen, width)
	}
	if d.page == 1 && d.chosen < len(records) {
		return contextMap(records[d.chosen], width)
	}
	if d.page == 2 && d.chosen < len(records) {
		return comparison(records, d.chosen, width)
	}
	return []string{fmt.Sprintf("iteration %d of %d", d.chosen+1, len(records))}
}
