package presentation

import (
	"strings"
	"testing"

	"fireplace/internal/event"
	"fireplace/internal/loop"
)

func TestLoopLinesAreOneSafeLine(t *testing.T) {
	const hostile = "done\n\x1b]0;owned\x07 really"
	for _, line := range []string{
		Iteration(loop.Record{Iteration: 2, Outcome: loop.Progress, Task: "T1", Summary: hostile}),
		Denial(event.Denied{Tool: "Bash", Target: hostile, Reason: "no"}),
	} {
		if strings.ContainsAny(line, "\n\x07") || strings.Contains(line, "\x1b]") || !strings.Contains(line, "really") {
			t.Errorf("%q", line)
		}
	}
}
