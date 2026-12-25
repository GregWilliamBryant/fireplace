package presentation

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func (m model) onKey(key tea.KeyMsg) (tea.Model, tea.Cmd) {
	if f, handled := m.navigate(key); handled {
		m.feed = f
		return m, nil
	}
	switch key.String() {
	case "ctrl+c", "esc":
		return m, tea.Quit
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
	case m.commands && !m.busy && strings.HasPrefix(text, "/"):
		return m.command(text)
	case m.interactive && text != "" && !m.busy:
		return m.submit(text)
	case m.interactive && text != "":
		return m, nil
	}
	m.feed = m.toggleExpanded()
	return m, nil
}
