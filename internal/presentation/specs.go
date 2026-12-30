package presentation

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// SpecList is one line for each spec, in the order given. A symbol marks where
// each stands. Styled adds colour, for a terminal: unfinished specs stand out and
// complete ones recede.
func SpecList(specs []loop.Listed, styled bool) string {
	// Names, states and milestones come from disk.
	type row struct{ name, state, tasks, milestone string }
	rows := make([]row, len(specs))
	var names, states, counts int
	for i, s := range specs {
		done, total := s.Progress()
		r := row{name: Plain(s.Name), state: Plain(s.State), tasks: fmt.Sprintf("%d/%d tasks", done, total), milestone: Plain(s.Milestone)}
		if r.milestone == "" {
			r.milestone = "no milestone"
		}
		rows[i] = r
		names = max(names, lipgloss.Width(r.name))
		if s.Unreadable == "" {
			states = max(states, lipgloss.Width(r.state))
			counts = max(counts, lipgloss.Width(r.tasks))
		}
	}
	paint := func(style lipgloss.Style, text string) string {
		if !styled {
			return text
		}
		return style.Render(text)
	}
	pad := func(text string, width int) string {
		return text + strings.Repeat(" ", max(width-lipgloss.Width(text), 0))
	}
	var out strings.Builder
	for i, s := range specs {
		r := rows[i]
		name := pad(r.name, names)
		rest := func() string { return pad(r.state, states) + "  " + pad(r.tasks, counts) + "  " + r.milestone }
		switch {
		case s.Unreadable != "":
			out.WriteString(paint(warnStyle, "! "+name+"  unreadable: "+Plain(s.Unreadable)))
		case s.Complete():
			out.WriteString(paint(mutedStyle, "✓ "+name+"  "+rest()))
		default:
			mark := "○ "
			if s.InProgress() {
				mark = "● "
			}
			out.WriteString(paint(promptStyle, mark+name) + "  " + rest())
		}
		out.WriteByte('\n')
	}
	return out.String()
}
