package presentation

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m model) onKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch key.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.cursor != following {
			return m.resume(), nil
		}
		return m, tea.Quit
	case "end":
		return m.resume(), nil
	case "up":
		return m.move(-1), nil
	case "down":
		return m.move(1), nil
	case "ctrl+d":
		return m.toggleRaw(), nil
	case "enter":
		return m.onEnter()
	}
	if !m.interactive {
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(key)
	return m, cmd
}

func (m model) onEnter() (tea.Model, tea.Cmd) {
	text := strings.TrimSpace(m.input.Value())
	switch {
	case m.interactive && text != "" && !m.busy:
		return m.submit(text)
	case m.interactive && text != "":
		return m, nil
	case m.cursor != following:
		return m.toggleExpanded(), nil
	}
	return m, nil
}

func (m model) move(delta int) model {
	count := len(m.timeline.Activities)
	if count == 0 {
		return m
	}
	if m.cursor == following {
		if delta > 0 {
			return m
		}
		m.cursor, m.seen = count-1, count
		m.offset = m.tailOffset()
		return m.follow()
	}
	m.cursor += delta
	switch {
	case m.cursor >= count:
		return m.resume()
	case m.cursor < 0:
		m.cursor = 0
	}
	return m.follow()
}

func (m model) resume() model {
	m.cursor = following
	return m
}

func (m model) toggleExpanded() model {
	id := m.timeline.Activities[m.cursor].ID
	m.expanded[id] = !m.expanded[id]
	if !m.expanded[id] {
		delete(m.raw, id)
	}
	return m.follow()
}

func (m model) toggleRaw() model {
	if m.cursor == following {
		return m
	}
	id := m.timeline.Activities[m.cursor].ID
	m.raw[id] = !m.raw[id]
	if m.raw[id] {
		m.expanded[id] = true
	}
	return m.follow()
}
