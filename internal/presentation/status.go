package presentation

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"fireplace/internal/loop"
)

// Header is where a loop stands as one line, cut to width. A width of 0 means no
// limit.
func Header(s loop.Status, width int) string {
	parts := []string{"no task"}
	if s.Task != "" {
		parts = []string{Plain(s.Task)}
	}
	parts = append(parts, fmt.Sprintf("iteration %d/%d", s.Iteration, s.Limit))
	if s.Task != "" {
		parts = append(parts, fmt.Sprintf("attempt %d", s.Attempts), "task "+elapsed(s.TaskElapsed))
	}
	parts = append(parts, "spec "+elapsed(s.SpecElapsed))
	segments := []segment{
		{"◆ " + Plain(s.Spec), lipgloss.NewStyle().Foreground(accent)},
		{" · " + strings.Join(parts, " · "), mutedStyle},
	}
	if width > 0 {
		segments = clip(segments, width)
	}
	var out strings.Builder
	for _, segment := range segments {
		out.WriteString(segment.style.Render(segment.text))
	}
	return out.String()
}

// LoopDisplay shows a loop as it runs.
type LoopDisplay interface {
	// Running is told how to ask where the iteration just started stands.
	Running(watch func(now time.Time) loop.Status)
	// Ended is given where the loop stands after an iteration.
	Ended(loop.Status)
	Print(line string)
}

// ShowLoop calls run with a display writing to out. Pinned, for a terminal, the
// header stays on the top line above the latest output, and all the output is
// printed when run returns. Otherwise the header is printed as a line at each
// iteration boundary.
func ShowLoop(out io.Writer, in *os.File, pinned bool, run func(LoopDisplay)) error {
	if !pinned {
		run(plainDisplay{out})
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	keys, restore := takeInput(in, out)
	defer restore()
	// No signal is handled and the terminal is not made raw, so that Ctrl-C
	// interrupts fp and claude as it does without the display.
	program := tea.NewProgram(loopModel{width: 80, height: 24, clock: time.Now},
		tea.WithContext(ctx), tea.WithOutput(out), tea.WithInput(keys),
		tea.WithoutSignalHandler(), tea.WithAltScreen())
	display := &pinnedDisplay{program: program}
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(display)
		program.Send(loopDoneMsg{})
	}()
	_, err := program.Run()
	cancel() // so that run is not left waiting on a display that has gone
	<-done
	for _, line := range display.lines {
		_, _ = fmt.Fprintln(out, line)
	}
	return err
}

type plainDisplay struct{ out io.Writer }

func (d plainDisplay) Running(watch func(time.Time) loop.Status) { d.Ended(watch(time.Now())) }
func (d plainDisplay) Ended(s loop.Status)                       { d.Print(Header(s, 0)) }
func (d plainDisplay) Print(line string)                         { _, _ = fmt.Fprintln(d.out, line) }

type pinnedDisplay struct {
	program *tea.Program
	lines   []string
}

func (d *pinnedDisplay) Running(watch func(time.Time) loop.Status) { d.program.Send(watchMsg(watch)) }
func (d *pinnedDisplay) Ended(s loop.Status)                       { d.program.Send(statusMsg(s)) }

func (d *pinnedDisplay) Print(line string) {
	d.lines = append(d.lines, line)
	d.program.Send(lineMsg(line))
}

type (
	watchMsg    func(time.Time) loop.Status
	statusMsg   loop.Status
	lineMsg     string
	tickMsg     struct{}
	loopDoneMsg struct{}
)

// keptLines is more than any terminal is tall.
const keptLines = 500

type loopModel struct {
	clock  func() time.Time
	watch  watchMsg // nil between iterations
	status *loop.Status
	lines  []string
	width  int
	height int
}

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (m loopModel) Init() tea.Cmd { return tick() }

func (m loopModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case watchMsg:
		m.watch = msg
		return m.look(), nil
	case statusMsg:
		s := loop.Status(msg)
		m.watch, m.status = nil, &s
	case lineMsg:
		m.lines = tail(append(m.lines, string(msg)), keptLines)
	case tickMsg:
		return m.look(), tick()
	case loopDoneMsg:
		return m, tea.Quit
	}
	return m, nil
}

func (m loopModel) look() loopModel {
	if m.watch != nil {
		s := m.watch(m.clock())
		m.status = &s
	}
	return m
}

func (m loopModel) View() string {
	width := max(m.width, 1)
	var pane []string
	for _, line := range m.lines {
		pane = append(pane, wrapLines(line, width)...)
	}
	header := ""
	if m.status != nil {
		header = Header(*m.status, width)
	}
	return strings.Join(append([]string{header}, tail(pane, max(m.height-1, 0))...), "\n")
}
