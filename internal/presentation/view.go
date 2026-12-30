package presentation

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

const (
	gutter = 2
)

type span struct{ start, end int }

func (m model) View() string {
	width := max(m.width, minWidth)
	if m.over != nil {
		header := m.header(width)
		return strings.Join(append(header, m.over.view(width, max(m.height-len(header), 2))...), "\n")
	}
	rows := append(m.header(width), m.view("↑ select · ctrl+c quit")...)
	return strings.Join(append(rows, m.footer(width)...), "\n")
}

func (m model) header(width int) []string {
	s := m.timeline.Session
	zones := []zone{
		{text("◆ "+firstNonEmpty(s.Model, "claude"), lipgloss.NewStyle().Foreground(accent)), 0},
		{text(m.activityState()+m.modeLabel(), mutedStyle), 0},
		{text(fmt.Sprintf("session $%.4f · %d %s", s.Cost, s.Turns, plural(s.Turns, "turn", "turns")), mutedStyle), 1},
	}
	rows := []string{title(width), statusBar(zones, width), meterRow(s, width)}
	if m.meter.source != nil {
		rows = append(rows, mutedStyle.Render(fit(usageText(m.meter.latest, m.now), width)))
	}
	return rows
}

func (m model) modeLabel() string {
	if m.mode == "" {
		return ""
	}
	return " · " + m.mode
}

func (m model) activityState() string {
	switch {
	case m.timeline.Session.State != "":
		return m.timeline.Session.State
	case m.busy:
		return "working"
	}
	return "idle"
}

func (m model) footer(width int) []string {
	if !m.interactive {
		return nil
	}
	m.input.Width = max(width-4, 1)
	return []string{m.input.View()}
}

// layout gives the feed the lines left between the header, hint and footer.
func (m model) layout() model {
	width := max(m.width, minWidth)
	m.pane = max(m.height-len(m.header(width))-len(m.footer(width))-1, 1)
	return m
}
