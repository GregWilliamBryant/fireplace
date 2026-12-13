package presentation

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"fireplace/internal/activity"
)

const (
	meterCells      = 16
	meterCellsShort = 8
	shortMeterBelow = 60
)

func meterRow(s activity.Session, width int) string {
	label := segment{"ctx ", mutedStyle}
	if s.Window == 0 {
		return spread(width, []segment{label, {compact(s.Context) + " tokens", mutedStyle}}, segment{}, plainFill)
	}
	fraction := float64(s.Context) / float64(s.Window)
	cells := meterCells
	if width < shortMeterBelow {
		cells = meterCellsShort
	}
	left := []segment{label, {boxes(fraction, cells), lipgloss.NewStyle().Foreground(pressure(fraction))}, {
		fmt.Sprintf(" %d%% %s/%s", int(fraction*100), compact(s.Context), compact(s.Window)), mutedStyle}}
	return spread(width, left, segment{compactions(s.Compactions), warnStyle}, plainFill)
}

func boxes(fraction float64, cells int) string {
	filled := int(fraction*float64(cells) + 0.5)
	if fraction > 0 && filled == 0 {
		filled = 1
	}
	filled = min(filled, cells)
	return strings.Repeat("■", filled) + strings.Repeat("□", cells-filled)
}

func pressure(fraction float64) lipgloss.Color {
	switch {
	case fraction < 0.5:
		return good
	case fraction < 0.75:
		return warn
	case fraction < 0.9:
		return accent
	}
	return bad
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
