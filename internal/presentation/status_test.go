package presentation

import (
	"bytes"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"fireplace/internal/loop"
)

var sample = loop.Status{
	Spec: "demo", Task: "T2", Iteration: 3, Limit: 50, Attempts: 2,
	TaskElapsed: 250 * time.Second, SpecElapsed: 62 * time.Minute,
}

func TestHeader(t *testing.T) {
	want := "◆ demo · T2 · iteration 3/50 · attempt 2 · task 4m10s · spec 1h02m"
	if got := Header(sample, 0); got != want {
		t.Errorf("%q", got)
	}
	idle := loop.Status{Spec: "demo", Iteration: 1, Limit: 50}
	if got := Header(idle, 0); got != "◆ demo · no task · iteration 1/50 · spec 0.0s" {
		t.Errorf("%q", got)
	}
}

func TestHeaderTruncatesToOneLine(t *testing.T) {
	long := sample
	long.Spec = strings.Repeat("loop-status-", 5) + "漢字"
	for _, s := range []loop.Status{sample, long} {
		for width := 1; width <= 100; width++ {
			got := Header(s, width)
			if lipgloss.Width(got) > width || strings.Contains(got, "\n") {
				t.Fatalf("width %d: %q is %d wide", width, got, lipgloss.Width(got))
			}
		}
	}
	if got := Header(sample, 12); got != "◆ demo · T2…" {
		t.Errorf("%q", got)
	}
}

func TestOutputThatIsNotATerminalGetsALineAtEachBoundary(t *testing.T) {
	var out bytes.Buffer
	err := ShowLoop(&out, nil, false, func(d LoopDisplay) {
		d.Running(func(time.Time) loop.Status { return sample })
		d.Print("iteration 3 · progress")
		d.Ended(sample)
	})
	header := Header(sample, 0)
	if want := header + "\niteration 3 · progress\n" + header + "\n"; err != nil || out.String() != want {
		t.Errorf("%v: %q", err, out.String())
	}
}

func TestPinnedHeaderStaysAboveTheLatestLines(t *testing.T) {
	now := time.Unix(100, 0)
	var m tea.Model = loopModel{clock: func() time.Time { return now }}
	step := func(msg tea.Msg) []string {
		m, _ = m.Update(msg)
		return strings.Split(m.View(), "\n")
	}
	step(tea.WindowSizeMsg{Width: 30, Height: 4})
	step(watchMsg(func(at time.Time) loop.Status {
		return loop.Status{Spec: "demo", Iteration: 1, Limit: 5, SpecElapsed: at.Sub(time.Unix(100, 0))}
	}))
	for _, line := range []string{"first", "second", "third", "fourth"} {
		step(lineMsg(line))
	}
	now = now.Add(7 * time.Second)
	rows := step(tickMsg{})
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "◆ demo · no task") || lipgloss.Width(rows[0]) > 30 ||
		strings.Join(rows[1:], ",") != "second,third,fourth" {
		t.Errorf("%q", rows)
	}
	// A long line is wrapped below the header, never pushing it off.
	rows = step(lineMsg(strings.Repeat("long ", 40)))
	if len(rows) != 4 || !strings.HasPrefix(rows[0], "◆ demo") {
		t.Errorf("%q", rows)
	}
	if rows = step(statusMsg(sample)); !strings.HasPrefix(rows[0], "◆ demo · T2") {
		t.Errorf("%q", rows)
	}
}

func TestPinnedDisplayPrintsEveryLineWhenTheLoopEnds(t *testing.T) {
	var out bytes.Buffer
	finished := make(chan error, 1)
	go func() {
		finished <- ShowLoop(&out, nil, true, func(d LoopDisplay) {
			d.Running(func(time.Time) loop.Status { return sample })
			d.Print("kept line")
			d.Ended(sample)
		})
	}()
	select {
	case err := <-finished:
		if err != nil || !strings.HasSuffix(out.String(), "kept line\n") {
			t.Errorf("%v: %q", err, out.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the display did not end with the loop")
	}
}
