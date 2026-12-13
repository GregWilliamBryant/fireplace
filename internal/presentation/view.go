package presentation

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"fireplace/internal/activity"
)

const (
	gutter = 2
)

type span struct{ start, end int }

func (m model) View() string {
	width := max(m.width, minWidth)
	height := m.paneHeight()
	lines, spans := m.flatten(m.appearanceOf)
	start := m.windowStart(spans, len(lines), height)
	pane := lines[start:min(start+height, len(lines))]
	for len(pane) < height {
		pane = append(pane, "")
	}
	rows := append(m.header(width), pane...)
	rows = append(rows, m.hint(width, start, spans))
	return strings.Join(append(rows, m.footer(width)...), "\n")
}

func (m model) header(width int) []string {
	s := m.timeline.Session
	left := []segment{{"◆ " + firstNonEmpty(s.Model, "claude"), lipgloss.NewStyle().Foreground(accent)}, {" · " + m.activityState() + m.modeLabel(), mutedStyle}}
	right := segment{fmt.Sprintf("session $%.4f · %d %s", s.Cost, s.Turns, plural(s.Turns, "turn", "turns")), mutedStyle}
	return []string{spread(width, left, right, plainFill), meterRow(s, width)}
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

func (m model) hint(width, start int, spans []span) string {
	var parts []string
	if earlier := countBefore(spans, start); earlier > 0 {
		parts = append(parts, fmt.Sprintf("↑ %d earlier", earlier))
	}
	if m.cursor == following {
		parts = append(parts, "↑ select · ctrl+c quit")
	} else {
		parts = append(parts, "↑↓ move · enter expand · ctrl+d raw · esc live")
		if fresh := len(m.timeline.Activities) - m.seen; fresh > 0 {
			parts = append(parts, fmt.Sprintf("%d new below", fresh))
		}
	}
	return mutedStyle.Render(fit(strings.Join(parts, " · "), width))
}

func countBefore(spans []span, start int) int {
	n := 0
	for _, s := range spans {
		if s.end <= start {
			n++
		}
	}
	return n
}

func (m model) appearanceOf(i int) appearance {
	acts := m.timeline.Activities
	a := acts[i]
	superseded := i < len(acts)-1
	ph := phaseOf(a, superseded, m.now, m.pacing)
	holding := holds(a, superseded, m.now, m.pacing)
	if holding {
		ph = live
	}
	return appearance{
		phase:   ph,
		holding: holding,
		detail:  m.expanded[a.ID],
		raw:     m.raw[a.ID],
		flash:   a.Running() && m.now.Sub(a.Updated) < flashDuration,
		dim:     ph == rolled && len(acts)-1-i >= recentActivities,
		spinner: m.spinner.View(),
		now:     m.now,
	}
}

func (m model) flatten(appearanceOf func(int) appearance) ([]string, []span) {
	width := max(m.width, minWidth) - gutter
	var lines []string
	var spans []span
	previousTall := false
	for i, a := range m.timeline.Activities {
		body := renderActivity(a, appearanceOf(i), width)
		tall := len(body) > 1 || a.Kind == activity.Prompt
		if len(lines) > 0 && (tall || previousTall) {
			lines = append(lines, "")
		}
		mark := "  "
		if i == m.cursor {
			mark = lipgloss.NewStyle().Foreground(accent).Render("▎ ")
		}
		spans = append(spans, span{len(lines), len(lines) + len(body)})
		for _, l := range body {
			lines = append(lines, mark+l)
		}
		previousTall = tall
	}
	return lines, spans
}

func (m model) paneHeight() int {
	width := max(m.width, minWidth)
	return max(m.height-len(m.header(width))-len(m.footer(width))-1, 1)
}

func (m model) tailOffset() int {
	lines, _ := m.flatten(m.appearanceOf)
	return max(len(lines)-m.paneHeight(), 0)
}

func (m model) windowStart(spans []span, total, height int) int {
	last := max(total-height, 0)
	if m.cursor == following || m.cursor >= len(spans) {
		return last
	}
	start, sel := m.offset, spans[m.cursor]
	if sel.start < start {
		start = sel.start
	}
	if sel.end > start+height {
		start = min(sel.start, sel.end-height)
	}
	return min(max(start, 0), last)
}

func (m model) follow() model {
	if m.cursor == following {
		return m
	}
	lines, spans := m.flatten(m.appearanceOf)
	m.offset = m.windowStart(spans, len(lines), m.paneHeight())
	return m
}
