package presentation

import (
	"fmt"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// tableRow is one iteration's figures. ok is false when the record carries no
// token usage, which is not the same as zero.
type tableRow struct {
	context, read, write, uncached int64
	cost                           *float64
	ok                             bool
}

func rowOf(r loop.Record) tableRow {
	if r.Usage == nil || r.Usage.Input == nil && r.Usage.CacheRead == nil && r.Usage.CacheWrite == nil {
		return tableRow{}
	}
	val := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	t := tableRow{read: val(r.Usage.CacheRead), write: val(r.Usage.CacheWrite), uncached: val(r.Usage.Input), cost: r.Usage.Cost, ok: true}
	t.context = t.read + t.write + t.uncached
	return t
}

// hitRate is cache-read tokens as a percentage of context, and whether there
// was any context to measure.
func (t tableRow) hitRate() (int, bool) {
	if !t.ok || t.context == 0 {
		return 0, false
	}
	return percent(int(t.read), int(t.context)), true
}

// iterationTable is the table page: one row per iteration, the row marked ▼
// where the hit rate fell from the iteration before.
func iterationTable(records []loop.Record, chosen, width int) []string {
	if len(records) == 0 {
		return []string{"no iterations recorded yet"}
	}
	lines := []string{mutedStyle.Render(fit(fmt.Sprintf("  %-4s %-14s %-5s %7s %7s %7s %7s %5s %8s", "iter", "spec", "task", "context", "read", "write", "new", "hit", "cost"), width))}
	prev, havePrev := 0, false
	for i, r := range records {
		t := rowOf(r)
		cursor, mark := " ", " "
		if i == chosen {
			cursor = "›"
		}
		hit, cost := "—", "—"
		cells := [4]string{"—", "—", "—", "—"}
		if t.ok {
			cells = [4]string{compact(int(t.context)), compact(int(t.read)), compact(int(t.write)), compact(int(t.uncached))}
		}
		if h, ok := t.hitRate(); ok {
			hit = fmt.Sprintf("%d%%", h)
			if havePrev && h < prev {
				mark = "▼"
			}
			prev, havePrev = h, true
		}
		if t.cost != nil {
			cost = fmt.Sprintf("$%.2f", *t.cost)
		}
		task := r.Worked
		if task == "" {
			task = r.Task
		}
		row := fmt.Sprintf("%s%-4d %-14s %-5s %7s %7s %7s %7s %5s %8s", cursor, r.Iteration, trunc(r.Spec, 14), trunc(task, 5), cells[0], cells[1], cells[2], cells[3], hit, cost)
		line := fit(row+" "+mark, width)
		if mark == "▼" {
			line = warnStyle.Render(line)
		}
		lines = append(lines, line)
	}
	return append(lines, mutedStyle.Render(fit("▼ hit rate lower than the iteration before", width)))
}

func trunc(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
