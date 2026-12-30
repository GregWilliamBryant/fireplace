package presentation

import (
	"fmt"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// Specs, reasons and paths are read from disk, so each line is made Plain.

// AutoChoice is the line printed when fp -auto takes a spec.
func AutoChoice(c loop.Choice) string {
	return Plain(fmt.Sprintf("▶ %s · %s", c.Name, c.Reason))
}

// AutoPlan is what fp -auto -dry-run prints.
func AutoPlan(order []loop.Choice, skipped []loop.Skip) string {
	var b strings.Builder
	if len(order) == 0 {
		b.WriteString("no spec is eligible to run\n")
	}
	for i, c := range order {
		b.WriteString(Plain(fmt.Sprintf("%d. %s · %s", i+1, c.Name, c.Reason)) + "\n")
	}
	for _, s := range skipped {
		b.WriteString(Plain(fmt.Sprintf("skip %s · %s", s.Name, s.Reason)) + "\n")
	}
	return b.String()
}

// AutoReport is what fp -auto prints when its run ends.
func AutoReport(r loop.AutoReport) string {
	var b strings.Builder
	line := func(format string, args ...any) {
		// The indent is ours; Plain would trim it.
		indent := format[:len(format)-len(strings.TrimLeft(format, " "))]
		b.WriteString(indent + Plain(fmt.Sprintf(format[len(indent):], args...)) + "\n")
	}
	line("auto run ended: %s", r.Stopped)
	for _, a := range r.Attempts {
		line("  %s · %s · %d iterations · %s", a.Spec, a.Ending, a.Iterations, a.Elapsed.Round(time.Second))
		switch a.Ending {
		case loop.EndDirection:
			line("    needs you: %s", a.Detail)
		case loop.EndComplete:
		default:
			if a.Detail != "" {
				line("    %s", a.Detail)
			}
		}
	}
	for _, s := range r.NotAttempted {
		line("  not attempted: %s · %s", s.Name, s.Reason)
	}
	for _, path := range r.Changed {
		line("  uncommitted: %s", path)
	}
	return b.String()
}
