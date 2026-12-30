package presentation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// SpecSource is where /specs reads the specs and how it starts one.
type SpecSource struct {
	List  func() ([]loop.Listed, error)
	Start func(ctx context.Context, name string) error
}

func specsCommand(m model, _ string) (model, tea.Cmd, error) {
	if m.specs.List == nil || m.specs.Start == nil {
		return m, nil, errors.New("specs are not available here")
	}
	listed, err := m.specs.List()
	if err != nil {
		return m, nil, err
	}
	m.over = newSpecMenu(listed, m.start)
	return m, nil, nil
}

// group is where a spec shows in the menu.
type group struct {
	title string
	specs []loop.Listed
}

type specMenu struct {
	groups   []group
	lines    []string // every line of the menu, dividers included
	selects  []int    // the line of each spec that can be selected
	names    []string // the spec of each selectable line
	cursor   int      // an index into selects
	offset   int
	startRun func(name string) tea.Cmd
}

func newSpecMenu(listed []loop.Listed, start func(string) tea.Cmd) *specMenu {
	by := func(a, b loop.Listed) int { return strings.Compare(a.Name, b.Name) }
	var todo, progress, done, other, unreadable []loop.Listed
	for _, s := range listed {
		switch {
		case s.Unreadable != "":
			unreadable = append(unreadable, s)
		case s.InProgress():
			progress = append(progress, s)
		case s.Complete():
			done = append(done, s)
		case s.State == "Todo":
			todo = append(todo, s)
		default:
			other = append(other, s)
		}
	}
	groups := []group{{"Todo", todo}, {"In progress", progress}, {"Complete", done}}
	if len(other) > 0 {
		groups = append(groups, group{"Other state", other})
	}
	if len(unreadable) > 0 {
		groups = append(groups, group{"Unreadable", unreadable})
	}
	menu := &specMenu{startRun: start}
	for i := range groups {
		slices.SortFunc(groups[i].specs, by)
		menu.groups = append(menu.groups, groups[i])
	}
	return menu
}

// build lays the menu out as lines, aligning the specs' columns as fp -specs does.
func (s *specMenu) build(width int) {
	var all []loop.Listed
	for _, g := range s.groups {
		all = append(all, g.specs...)
	}
	rows := strings.Split(SpecList(all, true), "\n")
	s.lines, s.selects, s.names = nil, nil, nil
	for _, g := range s.groups {
		s.lines = append(s.lines, divider(fmt.Sprintf("%s (%d)", g.title, len(g.specs)), width))
		for _, spec := range g.specs {
			row := rows[0]
			rows = rows[1:]
			if spec.Unreadable == "" {
				s.selects = append(s.selects, len(s.lines))
				s.names = append(s.names, spec.Name)
			}
			s.lines = append(s.lines, "  "+row)
		}
	}
	s.cursor = min(s.cursor, max(len(s.selects)-1, 0))
}

func divider(text string, width int) string {
	head := "── " + text + " "
	return dividerStyle.Render(head + strings.Repeat("─", max(width-lipgloss.Width(head), 0)))
}

func (s *specMenu) update(key tea.KeyMsg) (overlay, tea.Cmd) {
	switch key.String() {
	case "esc":
		return nil, nil
	case "up":
		s.cursor = max(s.cursor-1, 0)
	case "down":
		s.cursor = min(s.cursor+1, max(len(s.selects)-1, 0))
	case "enter":
		if len(s.names) == 0 {
			return s, nil
		}
		return nil, s.startRun(s.names[s.cursor])
	}
	return s, nil
}

func (s *specMenu) view(width, height int) []string {
	s.build(width)
	body := max(height-1, 1)
	if len(s.selects) > 0 {
		at := s.selects[s.cursor]
		s.offset = min(s.offset, at)
		s.offset = max(s.offset, at-body+1)
	}
	s.offset = max(min(s.offset, len(s.lines)-body), 0)
	rows := make([]string, 0, height)
	for i := s.offset; i < min(s.offset+body, len(s.lines)); i++ {
		line := s.lines[i]
		if len(s.selects) > 0 && i == s.selects[s.cursor] {
			line = promptStyle.Render("▸ ") + line[2:]
		}
		rows = append(rows, lipgloss.NewStyle().MaxWidth(width).Render(line))
	}
	for len(rows) < body {
		rows = append(rows, "")
	}
	return append(rows, mutedStyle.Render(fit("↑↓ select · enter start · esc back", width)))
}
