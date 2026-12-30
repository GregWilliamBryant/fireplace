package presentation

import (
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// browser is detail mode over recorded iterations, with no loop behind it.
// It stays open until the owner quits.
type browser struct {
	detail        detail
	records       []loop.Record
	width, height int
}

func newBrowser(records []loop.Record) browser {
	return browser{detail: detail{open: true, chosen: max(len(records)-1, 0)}, records: records, width: 80, height: 24}
}

func (b browser) Init() tea.Cmd { return nil }

func (b browser) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		b.width, b.height = msg.Width, msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "c", "esc", "q", "ctrl+c":
			return b, tea.Quit
		}
		b.detail, _ = b.detail.onKey(msg, len(b.records))
	}
	return b, nil
}

func (b browser) View() string {
	rows := b.detail.view(b.detail.body(b.records, b.width), b.width, b.height)
	return strings.Join(rows[:min(len(rows), max(b.height, 1))], "\n")
}

// BrowseIterations shows the recorded iterations in detail mode on the
// terminal until the owner closes it. It makes no model request.
func BrowseIterations(in io.Reader, out io.Writer, records []loop.Record) error {
	_, err := tea.NewProgram(newBrowser(records), tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
	return err
}
