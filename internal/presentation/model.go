package presentation

import (
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"fireplace/internal/compose"
	"fireplace/internal/event"
)

const following = -1

type eventMsg struct{ event event.Event }
type streamClosedMsg struct{}
type sendFailedMsg struct{ err error }

type model struct {
	conv        Conversation
	interactive bool
	prompt      string
	mode        string
	timeline    *compose.Timeline
	input       textinput.Model
	spinner     spinner.Model
	pacing      Pacing
	clock       func() time.Time
	now         time.Time
	width       int
	height      int
	busy        bool
	cursor      int
	offset      int
	seen        int
	expanded    map[int]bool
	raw         map[int]bool
}

func newModel(conv Conversation, opts Options, clock func() time.Time) model {
	input := textinput.New()
	input.Prompt = promptStyle.Render("❯ ")
	input.Focus()
	m := model{
		conv:        conv,
		interactive: opts.Interactive,
		prompt:      opts.Prompt,
		mode:        opts.Mode,
		timeline:    compose.New(),
		input:       input,
		spinner:     spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		pacing:      opts.Pacing.withDefaults(),
		clock:       clock,
		now:         clock(),
		width:       80,
		height:      24,
		cursor:      following,
		expanded:    map[int]bool{},
		raw:         map[int]bool{},
	}
	if opts.Prompt != "" {
		m.timeline.Submit(opts.Prompt, m.now)
		m.busy = true
	}
	return m
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick, textinput.Blink, m.listen()}
	if m.prompt != "" {
		cmds = append(cmds, m.send(m.prompt))
	}
	return tea.Batch(cmds...)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.now = m.clock()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m.follow(), nil
	case tea.KeyMsg:
		return m.onKey(msg)
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case eventMsg:
		return m.onEvent(msg.event)
	case sendFailedMsg:
		m.timeline.Apply(event.Failed{Err: msg.err}, m.now)
		return m, tea.Quit
	case streamClosedMsg:
		return m, tea.Quit
	}
	return m, nil
}

func (m model) onEvent(e event.Event) (tea.Model, tea.Cmd) {
	m.timeline.Apply(e, m.now)
	switch e.(type) {
	case event.Completed:
		m.busy = false
		if !m.interactive {
			return m, tea.Quit
		}
	case event.Failed:
		return m, tea.Quit
	}
	return m, m.listen()
}

func (m model) listen() tea.Cmd {
	events := m.conv.Events()
	return func() tea.Msg {
		e, ok := <-events
		if !ok {
			return streamClosedMsg{}
		}
		return eventMsg{e}
	}
}

func (m model) send(text string) tea.Cmd {
	return func() tea.Msg {
		if err := m.conv.Send(text); err != nil {
			return sendFailedMsg{err}
		}
		return nil
	}
}

func (m model) submit(text string) (model, tea.Cmd) {
	m.timeline.Submit(text, m.now)
	m.busy = true
	m.input.Reset()
	return m.resume(), m.send(text)
}

func (m model) transcript() string {
	lines, _ := m.flatten(func(i int) appearance {
		a := m.timeline.Activities[i]
		ap := appearance{phase: rolled, spinner: "…", now: m.now}
		if a.Pinned {
			ap.phase = settled
		}
		return ap
	})
	if lipgloss.ColorProfile() == termenv.Ascii {
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
	}
	return strings.Join(lines, "\n")
}
