package presentation

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// zone is one area of the status bar. A lower rank is more important, and rank 0
// is never dropped.
type zone struct {
	segments []segment
	rank     int
}

const zoneDivider = " │ "

var dividerStyle = lipgloss.NewStyle().Foreground(role("border"))

// title is the top line of the display: the name, then a rule to the edge.
func title(width int) string {
	name := "fireplace"
	if width <= len(name)+1 {
		return promptStyle.Render(fit(name, width))
	}
	return promptStyle.Render(name) + dividerStyle.Render(" "+strings.Repeat("─", width-len(name)-1))
}

// statusBar lays the zones out in one line separated by dividers. Where they do
// not fit, the least important are dropped first, then the rest is cut to width.
func statusBar(zones []zone, width int) string {
	for {
		if widthOfZones(zones) <= width {
			break
		}
		drop := -1
		for i, z := range zones {
			if z.rank > 0 && (drop < 0 || z.rank >= zones[drop].rank) {
				drop = i
			}
		}
		if drop < 0 {
			break
		}
		zones = append(append([]zone{}, zones[:drop]...), zones[drop+1:]...)
	}
	var segments []segment
	for i, z := range zones {
		if i > 0 {
			segments = append(segments, segment{zoneDivider, dividerStyle})
		}
		segments = append(segments, z.segments...)
	}
	segments = clip(segments, width)
	var out strings.Builder
	for _, s := range segments {
		out.WriteString(s.style.Render(s.text))
	}
	return out.String()
}

func widthOfZones(zones []zone) int {
	total := 0
	for i, z := range zones {
		if i > 0 {
			total += lipgloss.Width(zoneDivider)
		}
		total += widthOf(z.segments)
	}
	return total
}

func text(s string, style lipgloss.Style) []segment { return []segment{{s, style}} }
