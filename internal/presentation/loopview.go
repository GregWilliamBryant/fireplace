package presentation

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/compose"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

type (
	watchMsg     func(time.Time) loop.Status
	loopEventMsg struct{ event event.Event }
	endedMsg     struct {
		record loop.Record
		status loop.Status
	}
	pausedMsg   string
	warnedMsg   string
	tickMsg     struct{}
	loopDoneMsg struct{}
)

// loopModel is the pinned display: the loop's header above its activity.
type loopModel struct {
	feed
	clock   func() time.Time
	watch   watchMsg // nil between iterations
	status  *loop.Status
	height  int
	meter   meterState
	detail  detail
	records []loop.Record // the iterations that have ended
	held    string        // why the loop is holding back, while it is
	divider int           // the running iteration's divider
	// earlier is the transcript of activity no longer held, less the elided lines.
	earlier []string
	elided  int
}

func newLoopModel(clock func() time.Time) loopModel {
	f := newFeed(Pacing{}, clock())
	f.drawn = map[int]drawing{}
	return loopModel{feed: f, clock: clock}.resized(80, 24)
}

func (m loopModel) resized(width, height int) loopModel {
	m.width, m.height = width, height
	m.pane = max(height-len(m.chrome())-1, 1) // the hint is below the pane
	m.feed = m.follow()
	return m
}

// chrome is the lines pinned above the activity: the header, then the plan's
// usage, then why the loop is holding back while it is.
func (m loopModel) chrome() []string {
	width := max(m.width, 1)
	header := ""
	if m.status != nil {
		header = Header(*m.status, width)
	}
	lines := []string{title(width), header}
	if m.meter.source != nil {
		lines = append(lines, mutedStyle.Render(fit(usageText(m.meter.latest, m.now), width)))
	}
	if m.held != "" {
		lines = append(lines, warnStyle.Render(fit(m.held, width)))
	}
	return lines
}

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (m loopModel) Init() tea.Cmd { return tea.Batch(tick(), m.spinner.Tick, m.meter.read()) }

func (m loopModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.now = m.clock()
	if meter, cmd, ok := m.meter.update(msg); ok {
		m.meter = meter
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.resized(msg.Width, msg.Height), nil
	case tea.KeyMsg:
		// Only navigation: a loop takes no input, and no key ends it.
		if d, handled := m.detail.onKey(msg, len(m.records)); handled {
			m.detail = d
		} else if f, handled := m.navigate(msg); handled {
			m.feed = f
		} else if msg.String() == "enter" {
			m.feed = m.toggleExpanded()
		}
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case watchMsg:
		m.watch = msg
		s := msg(m.now)
		m.status, m.held = &s, ""
		m = m.resized(m.width, m.height)
		m.divider = m.timeline.Divide(dividerText(s.Iteration, s.Task), m.now)
		return m.trimmed(), nil
	case loopEventMsg:
		m.meter = m.meter.observe(msg.event, m.now)
		m.timeline.Apply(msg.event, m.now)
		trimLast(m.timeline)
		return m.trimmed(), nil
	case endedMsg:
		m.watch, m.status = nil, &msg.status
		m.records = append(m.records, msg.record)
		if msg.record.Worked != "" {
			m.timeline.Retitle(m.divider, dividerText(msg.record.Iteration, msg.record.Worked))
		}
		m.timeline.Note(iterationText(msg.record), msg.record.Outcome == loop.Failed, m.now)
		if msg.record.Disagreement != "" {
			m.timeline.Note(disagreementText(msg.record), false, m.now)
		}
		return m.trimmed(), nil
	case pausedMsg:
		m.held = Plain(string(msg))
		m = m.resized(m.width, m.height)
		m.timeline.Note(m.held, false, m.now)
		return m.trimmed(), nil
	case warnedMsg:
		m.timeline.Note(Plain(string(msg)), false, m.now)
		return m.trimmed(), nil
	case tickMsg:
		if m.watch != nil {
			s := m.watch(m.now)
			m.status = &s
			m.timeline.Retitle(m.divider, dividerText(s.Iteration, s.Task))
		}
		return m, tick()
	case loopDoneMsg:
		m.timeline.Settle(m.now)
		return m, tea.Quit
	}
	return m, nil
}

func dividerText(iteration int, task string) string {
	if task == "" {
		task = "no task"
	}
	return fmt.Sprintf("iteration %d · %s", iteration, Plain(task))
}

// trimmed lets go of the oldest activity once there is too much, keeping how it
// reads for the end of the run. A selected rollup is held on to for as long as
// there is room for twice as much.
func (m loopModel) trimmed() loopModel {
	acts := m.timeline.Activities
	if m.cursor != following && m.cursor >= len(acts) {
		// An empty message is withdrawn when it closes, and it may have been selected.
		m.cursor = len(acts) - 1
	}
	n := excess(acts, heldActivities)
	if m.cursor != following && n > m.cursor {
		n = max(m.cursor, excess(acts, 2*heldActivities))
	}
	if n == 0 {
		return m
	}
	gone := m.feed
	gone.timeline = &compose.Timeline{Activities: acts[:n]}
	gone.cursor = following
	m.earlier = append(m.earlier, strings.Split(gone.transcript(), "\n")...)
	if over := len(m.earlier) - keptTranscript; over > 0 {
		m.earlier = append([]string(nil), m.earlier[over:]...)
		m.elided += over
	}
	m.feed = m.drop(n)
	return m
}

func (m loopModel) View() string {
	if m.detail.open {
		rows := m.detail.view(m.detail.body(m.records, m.width), m.width, m.height)
		return strings.Join(rows[:min(len(rows), max(m.height, 1))], "\n")
	}
	rows := append(m.chrome(), m.view("↑ select · c detail · ctrl+c interrupt")...)
	return strings.Join(rows[:min(len(rows), max(m.height, 1))], "\n")
}

// printTranscript writes the run's activity as it is left in the terminal.
func (m loopModel) printTranscript(out io.Writer) {
	if m.elided > 0 {
		_, _ = fmt.Fprintf(out, "… %d earlier lines not kept\n", m.elided)
	}
	for _, line := range m.earlier {
		_, _ = fmt.Fprintln(out, line)
	}
	if len(m.timeline.Activities) > 0 {
		_, _ = fmt.Fprintln(out, m.transcript())
	}
}

// plainDisplay prints activity a line at a time, for output that is not a
// terminal.
type plainDisplay struct {
	out      io.Writer
	timeline *compose.Timeline
	meter    meterState
}

func newPlainDisplay(out io.Writer) *plainDisplay {
	return &plainDisplay{out: out, timeline: compose.New()}
}

func (d *plainDisplay) Running(watch func(time.Time) loop.Status) {
	d.print(Header(watch(time.Now()), 0))
	d.printUsage()
}

func (d *plainDisplay) printUsage() {
	if d.meter.source == nil {
		return
	}
	d.meter = d.meter.read1()
	d.print(usageText(d.meter.latest, time.Now()))
}

func (d *plainDisplay) Observe(e event.Event) {
	d.meter = d.meter.observe(e, time.Now())
	d.timeline.Apply(bounded(e), time.Now())
	trimLast(d.timeline)
	acts := d.timeline.Activities
	// The newest may still be added to, and one with calls out has no summary yet.
	n := 0
	for n < len(acts)-1 && !acts[n].Running() {
		n++
	}
	d.flush(max(n, excess(acts, heldActivities)))
}

func (d *plainDisplay) flush(n int) {
	if n == 0 {
		return
	}
	for _, a := range d.timeline.Activities[:n] {
		for _, line := range summaryLines(a) {
			d.print(line)
		}
	}
	d.timeline.Drop(n)
}

func (d *plainDisplay) Ended(r loop.Record, s loop.Status) {
	d.timeline.Settle(time.Now())
	d.flush(len(d.timeline.Activities))
	d.print(Iteration(r))
	if r.Disagreement != "" {
		d.print(Disagreement(r))
	}
	d.print(Header(s, 0))
	d.printUsage()
}

func (d *plainDisplay) Paused(message string) {
	d.print(Plain(message))
	d.printUsage()
}

func (d *plainDisplay) Warned(message string) { d.print(Plain(message)) }

func (d *plainDisplay) print(line string) { _, _ = fmt.Fprintln(d.out, line) }

// summaryLines is an activity rolled up, without styling.
func summaryLines(a activity.Activity) []string {
	var lines []string
	for _, r := range rowsFor(a, appearance{phase: rolled, spinner: "…", now: a.Updated}, skin{}, 200) {
		var line strings.Builder
		for _, s := range r.left {
			line.WriteString(s.text)
		}
		if r.right.text != "" {
			line.WriteString(" · " + r.right.text)
		}
		if text := strings.TrimRight(printable(line.String()), " "); text != "" {
			lines = append(lines, text)
		}
	}
	return lines
}
