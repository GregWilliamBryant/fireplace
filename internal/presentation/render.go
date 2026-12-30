package presentation

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/lipgloss"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

const (
	liveTailLines = 6
	rawOutputRows = 12
	outputTail    = 2
	errorPreview  = 40
	boxPadding    = 2
)

func breathe(rows []row) []row {
	return append(append([]row{{}}, rows...), row{})
}

type appearance struct {
	phase   phase
	detail  bool
	raw     bool
	flash   bool
	holding bool
	dim     bool
	spinner string
	now     time.Time
}

func (ap appearance) active(a activity.Activity) bool { return a.Running() || ap.holding }

type row struct {
	left  []segment
	right segment
}

func renderActivity(a activity.Activity, ap appearance, width int) []string {
	sk := skinOf(a).dimmed(ap.dim)
	return box(rowsFor(a, ap, sk, width-boxPadding), sk, width)
}

// box draws rows. Everything Claude or a tool wrote passes through here, so this
// is where it is stopped from driving the terminal.
func box(rows []row, sk skin, width int) []string {
	inner := width - boxPadding
	pad := sk.fill().Render(" ")
	lines := make([]string, len(rows))
	for i, r := range rows {
		left := make([]segment, len(r.left))
		for j, s := range r.left {
			left[j] = segment{printable(s.text), s.style}
		}
		right := segment{printable(r.right.text), r.right.style}
		lines[i] = pad + spread(inner, left, right, sk.fill()) + pad
	}
	return lines
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case unicode.IsControl(r):
			return -1
		}
		return r
	}, s)
}

func rowsFor(a activity.Activity, ap appearance, sk skin, width int) []row {
	switch a.Kind {
	case activity.Boundary:
		return wrapped("── "+a.Text, width, sk.strong())
	case activity.Prompt:
		return wrapped("❯ "+a.Text, width, sk.strong())
	case activity.Notice:
		return noticeRows(a, sk, width)
	case activity.Danger:
		return wrapped("⛔ DANGER · "+a.Text, width, sk.fail().Bold(true))
	case activity.Thinking:
		return []row{headline(a, ap, sk, titleOf(a, ap.active(a)), metrics(a, ap))}
	case activity.Message:
		return messageRows(a, ap, sk, width)
	case activity.Result:
		return resultRows(a, ap, sk, width)
	}
	return groupRows(a, ap, sk, width)
}

func wrapped(text string, width int, style lipgloss.Style) []row {
	var rows []row
	for _, l := range wrapLines(text, width) {
		rows = append(rows, row{left: []segment{{l, style}}})
	}
	return rows
}

func indented(rows []row, sk skin, spaces int) []row {
	gap := segment{strings.Repeat(" ", spaces), sk.fill()}
	for i := range rows {
		rows[i].left = append([]segment{gap}, rows[i].left...)
	}
	return rows
}

func headline(a activity.Activity, ap appearance, sk skin, title, right string) row {
	glyph, glyphStyle := glyphOf(a, ap, sk)
	titleStyle := sk.plain().Bold(ap.phase == live).Reverse(ap.flash)
	return row{
		left:  []segment{{glyph, glyphStyle}, {" ", sk.fill()}, {title, titleStyle}},
		right: segment{right, sk.quiet()},
	}
}

func glyphOf(a activity.Activity, ap appearance, sk skin) (string, lipgloss.Style) {
	switch {
	case ap.active(a):
		return ap.spinner, sk.strong()
	case a.Failing():
		return "✗", sk.fail()
	case a.Kind == activity.Message:
		return "•", sk.quiet()
	case a.Kind == activity.Thinking:
		return "·", sk.quiet()
	}
	return "✓", sk.ok()
}

func groupRows(a activity.Activity, ap appearance, sk skin, width int) []row {
	rows := []row{headline(a, ap, sk, titleOf(a, ap.active(a)), metrics(a, ap))}
	switch {
	case ap.detail:
		return append(rows, callDetail(a, ap.raw, sk, width)...)
	case ap.phase == rolled:
		return rows
	}
	return append(rows, groupBody(a, sk, width)...)
}

func groupBody(a activity.Activity, sk skin, width int) []row {
	call, ok := a.Latest()
	if !ok {
		return nil
	}
	inner := width - 2
	bar := segment{"┃ ", sk.quiet()}
	barred := func(text string, style lipgloss.Style) row {
		return row{left: []segment{bar, {fit(text, inner), style}}}
	}
	rows := []row{barred(firstNonEmpty(call.Target, call.Tool), sk.plain())}
	switch {
	case call.Returned && call.IsError:
		rows = append(rows, barred(firstLine(call.Output), sk.fail()))
	case call.Returned && a.Kind == activity.Execute:
		for _, l := range tail(nonEmptyLines(call.Output), outputTail) {
			rows = append(rows, barred(l, sk.quiet()))
		}
	}
	return rows
}

func callDetail(a activity.Activity, raw bool, sk skin, width int) []row {
	var rows []row
	for _, c := range a.Calls {
		rows = append(rows, row{left: []segment{{fit("▸ "+c.Tool+" "+c.Target, width), sk.plain()}}})
		if !c.Returned {
			rows = append(rows, row{left: []segment{{"    … running", sk.quiet()}}})
			continue
		}
		style := sk.quiet()
		if c.IsError {
			style = sk.fail()
		}
		rows = append(rows, row{left: []segment{{fit("    ↳ "+summarizeOutput(c.Output), width), style}}})
		if raw {
			rows = append(rows, rawRows(c, sk, width)...)
		}
	}
	return rows
}

func rawRows(c activity.Call, sk skin, width int) []row {
	rows := indented(wrapped(string(c.Input), width-6, sk.quiet()), sk, 6)
	out := nonEmptyLines(c.Output)
	rows = append(rows, indented(wrapped(strings.Join(tail(out, rawOutputRows), "\n"), width-6, sk.quiet()), sk, 6)...)
	if len(out) > rawOutputRows {
		rows = append(rows, row{left: []segment{{fmt.Sprintf("      … %d earlier lines", len(out)-rawOutputRows), sk.quiet()}}})
	}
	return rows
}

func messageRows(a activity.Activity, ap appearance, sk skin, width int) []row {
	text := strings.TrimSpace(a.Text)
	full := wrapped(text, width, sk.plain())
	head := headline(a, ap, sk, titleOf(a, ap.active(a)), "")
	switch {
	case ap.detail:
		return breathe(append([]row{head}, full...))
	case a.Pinned && !a.Running():
		return breathe(full)
	case ap.phase == rolled:
		return []row{{left: []segment{{"• ", sk.quiet()}, {oneLine(text), sk.quiet()}}}}
	}
	return breathe(append([]row{head}, tail(full, liveTailLines)...))
}

func resultRows(a activity.Activity, ap appearance, sk skin, width int) []row {
	head := headline(a, ap, sk, titleOf(a, false), resultMetrics(a, ap.phase == rolled))
	if ap.phase == rolled && !ap.detail {
		return []row{head}
	}
	var rows []row
	for _, f := range structuredFields(a.Structured) {
		if f.key != "" && len(rows) > 0 {
			rows = append(rows, row{})
		}
		rows = append(rows, fieldRows(f, sk, width)...)
	}
	if a.Text != "" {
		rows = append(rows, wrapped(a.Text, width, sk.fail())...)
	}
	if denied := deniedTools(a); len(denied) > 0 {
		rows = append(rows, row{left: []segment{{fit("⚠ permission denied: "+tally(denied), width), sk.caution()}}})
	}
	return breathe(append(rows, head))
}

func fieldRows(f field, sk skin, width int) []row {
	text := strings.TrimSpace(f.key + " " + f.value)
	var rows []row
	for i, l := range wrapLines(text, width) {
		if i == 0 && f.key != "" && strings.HasPrefix(l, f.key) {
			rows = append(rows, row{left: []segment{{f.key, sk.strong()}, {l[len(f.key):], sk.plain()}}})
			continue
		}
		rows = append(rows, row{left: []segment{{l, sk.plain()}}})
	}
	return rows
}

func deniedTools(a activity.Activity) []string {
	if a.Outcome == nil {
		return nil
	}
	return a.Outcome.Denied
}

func noticeRows(a activity.Activity, sk skin, width int) []row {
	if a.Failed {
		return wrapped("✗ "+a.Text, width, sk.fail())
	}
	return wrapped("⟳ "+a.Text, width, sk.plain())
}

func metrics(a activity.Activity, ap appearance) string {
	var parts []string
	if n := len(a.Calls); n > 1 {
		parts = append(parts, fmt.Sprintf("%d calls", n))
	}
	if f := a.Files(); f > 0 {
		parts = append(parts, fmt.Sprintf("%d %s", f, plural(f, "file", "files")))
	}
	if f := a.Failures(); f > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", f))
	}
	if timed(a) {
		parts = append(parts, elapsed(duration(a, ap.now)))
	}
	right := strings.Join(parts, " · ")
	if ap.phase == rolled && a.Failures() > 0 {
		right += " — " + fit(firstLine(a.FirstError()), errorPreview)
	}
	return right
}

func resultMetrics(a activity.Activity, short bool) string {
	o := a.Outcome
	if o == nil {
		return ""
	}
	parts := []string{fmt.Sprintf("%d %s", o.Turns, plural(o.Turns, "turn", "turns"))}
	if !short {
		parts = append(parts, fmt.Sprintf("%s in / %s out", compact(o.Tokens.Context()), compact(o.Tokens.Output)))
	}
	parts = append(parts, fmt.Sprintf("$%.4f", o.Cost), elapsed(o.Duration))
	return strings.Join(parts, " · ")
}

func timed(a activity.Activity) bool {
	return a.Kind == activity.Execute || a.Kind == activity.Delegate || a.Kind == activity.Thinking
}

func duration(a activity.Activity, now time.Time) time.Duration {
	if a.Running() {
		return now.Sub(a.Started)
	}
	return a.Finished.Sub(a.Started)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func tally(names []string) string {
	counts := map[string]int{}
	var order []string
	for _, n := range names {
		if counts[n] == 0 {
			order = append(order, n)
		}
		counts[n]++
	}
	for i, n := range order {
		if counts[n] > 1 {
			order[i] = fmt.Sprintf("%s ×%d", n, counts[n])
		}
	}
	return strings.Join(order, ", ")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
