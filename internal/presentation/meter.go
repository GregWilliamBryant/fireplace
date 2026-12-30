package presentation

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

const (
	meterCells      = 16
	meterCellsShort = 8
	shortMeterBelow = 60
	textOnlyBelow   = 36
)

// Cache states are told apart by glyph as well as colour.
var (
	readCell  = segmentStyle("█", good)
	writeCell = segmentStyle("▒", accent)
	freshCell = segmentStyle("░", warn)
)

type cell struct {
	glyph string
	style lipgloss.Style
}

func segmentStyle(glyph string, c lipgloss.Color) cell {
	return cell{glyph, lipgloss.NewStyle().Foreground(c)}
}

func meterRow(s activity.Session, width int) string {
	label := segment{"ctx ", mutedStyle}
	if s.Context == 0 {
		return spread(width, []segment{label, {"waiting for usage", mutedStyle}}, segment{}, plainFill)
	}
	c := s.Cache
	hit := fmt.Sprintf("hit %d%%", percent(c.Read, s.Context))
	detail := fmt.Sprintf("read %s · write %s · new %s", compact(c.Read), compact(c.Write), compact(c.Uncached))
	right := segment{compactions(s.Compactions), warnStyle}
	if s.Window == 0 {
		return spread(width, []segment{label, {compact(s.Context) + " tokens · " + hit + " · " + detail, mutedStyle}}, right, plainFill)
	}
	share := fmt.Sprintf("%d%%", int(float64(s.Context)/float64(s.Window)*100))
	cells := meterCells
	if width < shortMeterBelow {
		cells = meterCellsShort
	}
	if width < textOnlyBelow {
		return spread(width, []segment{label, {share + " · " + hit, mutedStyle}}, right, plainFill)
	}
	left := append([]segment{label}, bar(c, s.Window, cells)...)
	text := fmt.Sprintf(" %s %s/%s · %s", share, compact(s.Context), compact(s.Window), hit)
	if full := text + " · " + detail; widthOf(left)+len(full)+len(right.text)+2 <= width {
		text = full
	}
	return spread(width, append(left, segment{text, mutedStyle}), right, plainFill)
}

func percent(part, whole int) int {
	if whole <= 0 {
		return 0
	}
	return int(float64(part) / float64(whole) * 100)
}

// bar spreads the window over cells, the used share split by cache state.
func bar(c activity.Cache, window, cells int) []segment {
	scale := func(n int) int { return int(float64(n)/float64(window)*float64(cells) + 0.5) }
	counts := []int{scale(c.Read), scale(c.Write), scale(c.Uncached)}
	for i, n := range []int{c.Read, c.Write, c.Uncached} {
		if n > 0 && counts[i] == 0 {
			counts[i] = 1
		}
	}
	var out []segment
	used := 0
	for i, k := range []cell{readCell, writeCell, freshCell} {
		n := min(counts[i], cells-used)
		used += n
		if n > 0 {
			out = append(out, segment{strings.Repeat(k.glyph, n), k.style})
		}
	}
	return append(out, segment{strings.Repeat("·", cells-used), mutedStyle})
}

func compactions(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "⟳ compacted"
	}
	return fmt.Sprintf("⟳ compacted ×%d", n)
}
