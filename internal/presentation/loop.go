package presentation

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"fireplace/internal/event"
	"fireplace/internal/loop"
)

// Plain makes agent-written text safe to print as one line: control characters,
// which could drive the terminal, are removed.
func Plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, oneLine(s))
}

// Denial is a refused tool call as one line of output.
func Denial(d event.Denied) string {
	return brick.fail().Bold(true).Render("⛔ DANGER · " + Plain(fmt.Sprintf("denied %s %s: %s", d.Tool, d.Target, d.Reason)))
}

// Disagreement is where a report and spec.md differed, as one line of output.
func Disagreement(r loop.Record) string {
	return warnStyle.Render(Plain(fmt.Sprintf("iteration %d · spec.md is taken over the report: %s", r.Iteration, r.Disagreement)))
}

// Iteration is how one iteration of a loop ended, as one line of output.
func Iteration(r loop.Record) string {
	parts := []string{fmt.Sprintf("iteration %d", r.Iteration), string(r.Outcome)}
	// The task is the one spec.md bears out, whatever the report named.
	for _, s := range []string{r.Worked, r.Summary, r.Error} {
		if s != "" {
			parts = append(parts, Plain(s))
		}
	}
	parts = append(parts, elapsed(r.Ended.Sub(r.Started)))
	style := lipgloss.NewStyle()
	switch r.Outcome {
	case loop.Failed:
		style = style.Foreground(bad)
	case loop.Unknown, loop.Interrupted, loop.NeedsDirection:
		style = warnStyle
	}
	return style.Render(strings.Join(parts, " · "))
}
