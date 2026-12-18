package presentation

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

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

// Disagreement is where a report and spec.md differed, as one line of output.
func Disagreement(r loop.Record) string {
	return warnStyle.Render(disagreementText(r))
}

func disagreementText(r loop.Record) string {
	return Plain(fmt.Sprintf("iteration %d · spec.md is taken over the report: %s", r.Iteration, r.Disagreement))
}

func iterationText(r loop.Record) string {
	parts := []string{fmt.Sprintf("iteration %d", r.Iteration), string(r.Outcome)}
	// The task is the one spec.md bears out, whatever the report named.
	for _, s := range []string{r.Worked, r.Summary, r.Error} {
		if s != "" {
			parts = append(parts, Plain(s))
		}
	}
	parts = append(parts, elapsed(r.Ended.Sub(r.Started)))
	return strings.Join(parts, " · ")
}

// Iteration is how one iteration of a loop ended, as one line of output.
func Iteration(r loop.Record) string {
	style := lipgloss.NewStyle()
	switch r.Outcome {
	case loop.Failed:
		style = style.Foreground(bad)
	case loop.Unknown, loop.Interrupted, loop.Limited, loop.NeedsDirection:
		style = warnStyle
	}
	return style.Render(iterationText(r))
}
