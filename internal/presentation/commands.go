package presentation

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// command is a slash command: a name, a one-line description and a handler.
// registry is the one place commands are added; the prompt recognises whatever
// it lists.
type command struct {
	name        string // without the slash, in lower case
	description string
	run         func(m model, args string) (model, tea.Cmd, error)
}

func registry() []command {
	return []command{
		{"help", "list the commands", helpCommand},
		{"specs", "list the specs and start one", specsCommand},
	}
}

// commandNames is every registered command, as typed and in order.
func commandNames(cmds []command) string {
	names := make([]string, len(cmds))
	for i, c := range cmds {
		names[i] = "/" + c.name
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// slash reports whether a line asks for a command, and splits it into the name,
// in lower case, and the arguments.
func slash(text string) (name, args string, ok bool) {
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	name, args, _ = strings.Cut(text[1:], " ")
	return strings.ToLower(name), strings.TrimSpace(args), true
}

// command runs a line that starts with a slash, and never sends it to Claude.
// A handler that fails is shown and leaves the prompt as it was.
func (m model) command(text string) (model, tea.Cmd) {
	m.input.Reset()
	name, args, _ := slash(text)
	cmds := registry()
	for _, c := range cmds {
		if c.name != name {
			continue
		}
		next, cmd, err := c.run(m, args)
		if err != nil {
			next.note("/"+c.name+" failed: "+Plain(err.Error()), true)
		}
		return next, cmd
	}
	m.note(fmt.Sprintf("unknown command %s: commands are %s", Plain("/"+name), commandNames(cmds)), true)
	return m, nil
}

// note adds a line to the conversation that is not from Claude.
func (m *model) note(text string, failed bool) {
	m.timeline.Note(text, failed, m.now)
	m.feed = m.resume()
}

func helpCommand(m model, _ string) (model, tea.Cmd, error) {
	cmds := registry()
	sort.Slice(cmds, func(i, j int) bool { return cmds[i].name < cmds[j].name })
	for _, c := range cmds {
		m.note("/"+c.name+" · "+c.description, false)
	}
	return m, nil, nil
}

// overlay is a view a command shows over the prompt. It takes the keys and
// draws everything below the header until update returns nil, which returns to
// the prompt.
type overlay interface {
	update(msg tea.KeyMsg) (overlay, tea.Cmd)
	view(width, height int) []string
}

// ranMsg is how a spec started from /specs ended.
type ranMsg struct {
	name string
	err  error
}

// handOver gives the terminal to run until it returns, as the command line
// would have it, and then comes back to the prompt.
type handOver struct{ run func() error }

func (h handOver) Run() error        { return h.run() }
func (handOver) SetStdin(io.Reader)  {}
func (handOver) SetStdout(io.Writer) {}
func (handOver) SetStderr(io.Writer) {}

func (m model) start(name string) tea.Cmd {
	ctx := m.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	return tea.Exec(handOver{func() error { return m.specs.Start(ctx, name) }}, func(err error) tea.Msg {
		return ranMsg{name, err}
	})
}

func (m model) ran(msg ranMsg) model {
	if msg.err != nil {
		m.note("spec "+Plain(msg.name)+": "+Plain(msg.err.Error()), true)
	} else {
		m.note("spec "+Plain(msg.name)+" ended: Complete", false)
	}
	return m
}
