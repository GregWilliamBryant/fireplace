package presentation

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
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

// outcomeText is how an iteration ended. A review, fix or rework says what it
// was, and for a review its verdict, in place of "progress": its report is not
// about whether the spec is done. A failure keeps its outcome.
func outcomeText(r loop.Record) string {
	if r.Kind == loop.KindWork {
		return string(r.Outcome)
	}
	label := string(r.Kind)
	if r.Verdict != "" {
		label += ": " + string(r.Verdict)
	}
	if r.Outcome == loop.Progress || r.Outcome == loop.Complete {
		return label
	}
	return label + " " + string(r.Outcome)
}

func iterationText(r loop.Record) string {
	parts := []string{fmt.Sprintf("iteration %d", r.Iteration), outcomeText(r)}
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
