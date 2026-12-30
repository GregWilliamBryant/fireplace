package presentation

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

type eventMsg struct{ event event.Event }
type streamClosedMsg struct{}
type sendFailedMsg struct{ err error }

type model struct {
	feed
	conv        Conversation
	interactive bool
	prompt      string
	mode        string
	input       textinput.Model
	clock       func() time.Time
	height      int
	busy        bool
	meter       meterState
	commands    bool // a line starting with / is a command
	specs       SpecSource
	ctx         context.Context
	over        overlay
}

func newModel(conv Conversation, opts Options, clock func() time.Time) model {
	input := textinput.New()
	input.Prompt = promptStyle.Render("❯ ")
	input.Focus()
	m := model{
		feed:        newFeed(opts.Pacing, clock()),
		conv:        conv,
		interactive: opts.Interactive,
		prompt:      opts.Prompt,
		mode:        opts.Mode,
		input:       input,
		clock:       clock,
		height:      24,
		meter:       newMeterState(opts.Context, opts.Usage),
		commands:    opts.Interactive && opts.Terminal,
		specs:       opts.Specs,
		ctx:         opts.Context,
	}
	m = m.layout()
	if opts.Prompt != "" {
		m.timeline.Submit(opts.Prompt, m.now)
		m.busy = true
	}
	return m
}

func (m model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.spinner.Tick, textinput.Blink, m.listen(), m.meter.read()}
	if m.prompt != "" {
		cmds = append(cmds, m.send(m.prompt))
	}
	return tea.Batch(cmds...)
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.now = m.clock()
	if meter, cmd, ok := m.meter.update(msg); ok {
		m.meter = meter
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m = m.layout()
		m.feed = m.follow()
		return m, nil
	case ranMsg:
		return m.ran(msg), nil
	case tea.KeyMsg:
		if m.over != nil {
			if k := msg.String(); k == "ctrl+c" {
				return m, tea.Quit
			}
			var cmd tea.Cmd
			m.over, cmd = m.over.update(msg)
			return m, cmd
		}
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
	m.meter = m.meter.observe(e, m.now)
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
	m.feed = m.resume()
	return m, m.send(text)
}
