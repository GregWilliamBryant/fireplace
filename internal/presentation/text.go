package presentation

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const minWidth = 24

type segment struct {
	text  string
	style lipgloss.Style
}

func wrapLines(text string, width int) []string {
	rendered := lipgloss.NewStyle().Width(max(width, 1)).Render(text)
	lines := strings.Split(rendered, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return lines
}

func spread(width int, left []segment, right segment, fill lipgloss.Style) string {
	rightWidth := lipgloss.Width(right.text)
	if widthOf(left)+rightWidth+2 > width {
		right, rightWidth = segment{}, 0
	}
	left = clip(left, width-rightWidth)
	var out strings.Builder
	for _, s := range left {
		out.WriteString(s.style.Render(s.text))
	}
	if gap := width - widthOf(left) - rightWidth; gap > 0 {
		out.WriteString(fill.Render(strings.Repeat(" ", gap)))
	}
	if rightWidth > 0 {
		out.WriteString(right.style.Render(right.text))
	}
	return out.String()
}

func clip(segments []segment, width int) []segment {
	var out []segment
	for _, s := range segments {
		room := width - widthOf(out)
		if room <= 0 {
			break
		}
		s.text = fit(s.text, room)
		out = append(out, s)
	}
	return out
}

func widthOf(segments []segment) int {
	total := 0
	for _, s := range segments {
		total += lipgloss.Width(s.text)
	}
	return total
}

func fit(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	var out []rune
	used := 0
	for _, r := range s {
		w := lipgloss.Width(string(r))
		if used+w > width-1 {
			break
		}
		out = append(out, r)
		used += w
	}
	return string(out) + "…"
}

func tail[T any](items []T, n int) []T {
	if len(items) <= n {
		return items
	}
	return items[len(items)-n:]
}
