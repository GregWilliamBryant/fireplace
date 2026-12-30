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

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// Header is where a loop stands as one line, cut to width. A width of 0 means no
// limit.
func Header(s loop.Status, width int) string {
	activity := []string{"no task"}
	if s.Task != "" {
		activity = []string{Plain(s.Task)}
	}
	activity = append(activity, fmt.Sprintf("iteration %d/%d", s.Iteration, s.Limit))
	times := []string{"spec " + elapsed(s.SpecElapsed)}
	if s.Task != "" {
		activity = append(activity, fmt.Sprintf("attempt %d", s.Attempts))
		times = append([]string{"task " + elapsed(s.TaskElapsed)}, times...)
	}
	zones := []zone{
		{text("◆ "+Plain(s.Spec), lipgloss.NewStyle().Foreground(accent)), 0},
		{text(strings.Join(activity, " · "), mutedStyle), 0},
		{text(strings.Join(times, " · "), mutedStyle), 1},
	}
	if width <= 0 {
		width = 1 << 20
	}
	return statusBar(zones, width)
}

// LoopDisplay shows a loop as it runs.
type LoopDisplay interface {
	// Running is told how to ask where the iteration just started stands.
	Running(watch func(now time.Time) loop.Status)
	// Observe is given each event of the running iteration.
	Observe(event.Event)
	// Ended is given how an iteration ended and where the loop stands after it.
	Ended(loop.Record, loop.Status)
	// Paused is given why the loop is holding back and until when. It holds until
	// the next iteration is Running.
	Paused(message string)
	// Warned is given why the loop cannot pace.
	Warned(message string)
}

// ShowLoop calls run with a display writing to out. Pinned, for a terminal, the
// header stays on the top line above the loop's activity, and the activity is
// printed when run returns. Otherwise activity is printed as plain lines, and
// the header at each iteration boundary. The plan's usage is shown from source,
// read with parent, unless source is nil.
func ShowLoop(parent context.Context, out io.Writer, in *os.File, pinned bool, source UsageSource, run func(LoopDisplay)) error {
	meter := newMeterState(parent, source)
	if !pinned {
		display := newPlainDisplay(out)
		display.meter = meter
		run(display)
		return nil
	}
	// Not parent, whose cancellation the display outlives to show how run ended.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	model := newLoopModel(time.Now)
	model.meter = meter
	keys, restore := takeInput(in, out)
	defer restore()
	// No signal is handled and the terminal is not made raw, so that Ctrl-C
	// interrupts fp and claude as it does without the display.
	program := tea.NewProgram(model,
		tea.WithContext(ctx), tea.WithOutput(out), tea.WithInput(keys),
		tea.WithoutSignalHandler(), tea.WithAltScreen())
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(pinnedDisplay{program})
		program.Send(loopDoneMsg{})
	}()
	final, err := program.Run()
	cancel() // so that run is not left waiting on a display that has gone
	<-done
	if m, ok := final.(loopModel); ok {
		m.printTranscript(out)
	}
	return err
}

type pinnedDisplay struct{ program *tea.Program }

func (d pinnedDisplay) Running(watch func(time.Time) loop.Status) { d.program.Send(watchMsg(watch)) }
func (d pinnedDisplay) Observe(e event.Event)                     { d.program.Send(loopEventMsg{bounded(e)}) }
func (d pinnedDisplay) Ended(r loop.Record, s loop.Status)        { d.program.Send(endedMsg{r, s}) }
func (d pinnedDisplay) Paused(message string)                     { d.program.Send(pausedMsg(message)) }
func (d pinnedDisplay) Warned(message string)                     { d.program.Send(warnedMsg(message)) }
