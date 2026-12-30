package presentation

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/compose"
)

const following = -1

// feed is a session's activity as sections and rollups, with the user's
// selection in it. Chat and loops both show one, inside their own chrome.
type feed struct {
	timeline *compose.Timeline
	spinner  spinner.Model
	pacing   Pacing
	now      time.Time
	width    int
	pane     int // lines the feed has to draw in
	cursor   int
	offset   int
	seen     int
	expanded map[int]bool
	raw      map[int]bool
	// drawn holds the lines of finished activities by ID, for a feed long enough
	// that drawing all of it for every frame is too slow. Nil draws afresh.
	drawn map[int]drawing
}

// drawing is an activity's lines, and everything they were drawn from that can
// still change once it has finished.
type drawing struct {
	from  drawingKey
	lines []string
}

type drawingKey struct {
	appearance            appearance
	width, calls          int
	text                  string
	updated, finishedTime time.Time
}

func (f feed) render(a activity.Activity, ap appearance, width int) []string {
	if f.drawn == nil || ap.active(a) || ap.flash {
		return renderActivity(a, ap, width)
	}
	key := drawingKey{ap, width, len(a.Calls), a.Text, a.Updated, a.Finished}
	// Neither shows on an activity that is not running.
	key.appearance.spinner, key.appearance.now = "", time.Time{}
	if ap.phase == rolled && ap.spinner == "…" {
		key.appearance.spinner = "…" // a transcript, drawn apart from the display
	}
	if d, ok := f.drawn[a.ID]; ok && d.from == key {
		return d.lines
	}
	lines := renderActivity(a, ap, width)
	f.drawn[a.ID] = drawing{key, lines}
	return lines
}

func newFeed(pacing Pacing, now time.Time) feed {
	return feed{
		timeline: compose.New(),
		spinner:  spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		pacing:   pacing.withDefaults(),
		now:      now,
		width:    80,
		pane:     1,
		cursor:   following,
		expanded: map[int]bool{},
		raw:      map[int]bool{},
	}
}

// navigate handles the keys that select, expand and collapse rollups, and
// reports whether key was one. Enter is left to the caller, which may have
// another use for it.
func (f feed) navigate(key tea.KeyMsg) (feed, bool) {
	switch key.String() {
	case "esc":
		if f.cursor == following {
			return f, false
		}
		return f.resume(), true
	case "end":
		return f.resume(), true
	case "up":
		return f.move(-1), true
	case "down":
		return f.move(1), true
	case "ctrl+d":
		return f.toggleRaw(), true
	}
	return f, false
}

func (f feed) move(delta int) feed {
	count := len(f.timeline.Activities)
	if count == 0 {
		return f
	}
	if f.cursor == following {
		if delta > 0 {
			return f
		}
		f.cursor, f.seen = count-1, count
		f.offset = f.tailOffset()
		return f.follow()
	}
	f.cursor += delta
	switch {
	case f.cursor >= count:
		return f.resume()
	case f.cursor < 0:
		f.cursor = 0
	}
	return f.follow()
}

// drop forgets the oldest n activities, leaving the selection on the same one
// if it is still held.
func (f feed) drop(n int) feed {
	if f.cursor != following {
		_, spans := f.flatten(f.appearanceOf)
		if n < len(spans) {
			f.offset = max(f.offset-spans[n].start, 0)
		}
		f.cursor, f.seen = max(f.cursor-n, 0), max(f.seen-n, 0)
	}
	for _, a := range f.timeline.Activities[:n] {
		delete(f.expanded, a.ID)
		delete(f.raw, a.ID)
		delete(f.drawn, a.ID)
	}
	f.timeline.Drop(n)
	return f.follow()
}

func (f feed) resume() feed {
	f.cursor = following
	return f
}

func (f feed) toggleExpanded() feed {
	if f.cursor == following {
		return f
	}
	id := f.timeline.Activities[f.cursor].ID
	f.expanded[id] = !f.expanded[id]
	if !f.expanded[id] {
		delete(f.raw, id)
	}
	return f.follow()
}

func (f feed) toggleRaw() feed {
	if f.cursor == following {
		return f
	}
	id := f.timeline.Activities[f.cursor].ID
	f.raw[id] = !f.raw[id]
	if f.raw[id] {
		f.expanded[id] = true
	}
	return f.follow()
}

func (f feed) appearanceOf(i int) appearance {
	acts := f.timeline.Activities
	a := acts[i]
	superseded := i < len(acts)-1
	ph := phaseOf(a, superseded, f.now, f.pacing)
	holding := holds(a, superseded, f.now, f.pacing)
	if holding {
		ph = live
	}
	return appearance{
		phase:   ph,
		holding: holding,
		detail:  f.expanded[a.ID],
		raw:     f.raw[a.ID],
		flash:   a.Running() && f.now.Sub(a.Updated) < flashDuration,
		dim:     ph == rolled && len(acts)-1-i >= recentActivities,
		spinner: f.spinner.View(),
		now:     f.now,
	}
}

func (f feed) flatten(appearanceOf func(int) appearance) ([]string, []span) {
	width := max(f.width, minWidth) - gutter
	var lines []string
	var spans []span
	previousTall := false
	for i, a := range f.timeline.Activities {
		body := f.render(a, appearanceOf(i), width)
		tall := len(body) > 1 || a.Kind == activity.Prompt
		if len(lines) > 0 && (tall || previousTall) {
			lines = append(lines, "")
		}
		mark := "  "
		if i == f.cursor {
			mark = lipgloss.NewStyle().Foreground(accent).Render("▎ ")
		}
		spans = append(spans, span{len(lines), len(lines) + len(body)})
		for _, l := range body {
			lines = append(lines, mark+l)
		}
		previousTall = tall
	}
	return lines, spans
}

// view is the pane, padded to its height, followed by the hint line.
func (f feed) view(idle string) []string {
	lines, spans := f.flatten(f.appearanceOf)
	start := f.windowStart(spans, len(lines))
	rows := append([]string{}, lines[start:min(start+f.pane, len(lines))]...)
	for len(rows) < f.pane {
		rows = append(rows, "")
	}
	return append(rows, f.hint(idle, start, spans))
}

func (f feed) hint(idle string, start int, spans []span) string {
	var parts []string
	if earlier := countBefore(spans, start); earlier > 0 {
		parts = append(parts, fmt.Sprintf("↑ %d earlier", earlier))
	}
	if f.cursor == following {
		parts = append(parts, idle)
	} else {
		parts = append(parts, "↑↓ move · enter expand · ctrl+d raw · esc live")
		if fresh := len(f.timeline.Activities) - f.seen; fresh > 0 {
			parts = append(parts, fmt.Sprintf("%d new below", fresh))
		}
	}
	return mutedStyle.Render(fit(strings.Join(parts, " · "), max(f.width, minWidth)))
}

func countBefore(spans []span, start int) int {
	n := 0
	for _, s := range spans {
		if s.end <= start {
			n++
		}
	}
	return n
}

func (f feed) tailOffset() int {
	lines, _ := f.flatten(f.appearanceOf)
	return max(len(lines)-f.pane, 0)
}

func (f feed) windowStart(spans []span, total int) int {
	last := max(total-f.pane, 0)
	if f.cursor == following || f.cursor >= len(spans) {
		return last
	}
	start, sel := f.offset, spans[f.cursor]
	if sel.start < start {
		start = sel.start
	}
	if sel.end > start+f.pane {
		start = min(sel.start, sel.end-f.pane)
	}
	return min(max(start, 0), last)
}

func (f feed) follow() feed {
	if f.cursor == following {
		return f
	}
	lines, spans := f.flatten(f.appearanceOf)
	f.offset = f.windowStart(spans, len(lines))
	return f
}

// transcript is the activity as it is left in the terminal.
func (f feed) transcript() string {
	lines, _ := f.flatten(func(i int) appearance {
		ap := appearance{phase: rolled, spinner: "…", now: f.now}
		if f.timeline.Activities[i].Pinned {
			ap.phase = settled
		}
		return ap
	})
	if lipgloss.ColorProfile() == termenv.Ascii {
		for i := range lines {
			lines[i] = strings.TrimRight(lines[i], " ")
		}
	}
	return strings.Join(lines, "\n")
}
