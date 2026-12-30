package presentation

import (
	"fmt"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/transcript"
)

// reuse splits this context against the previous one: reused tokens were
// served from cache and were in the previous context, changed tokens replace
// previous ones that were not reused, and added tokens are the rest.
func reuse(prev, cur tableRow) (reused, added, changed int) {
	reused = min(int(cur.read), int(prev.context))
	changed = min(int(prev.context)-reused, int(cur.context)-reused)
	added = int(cur.context) - reused - changed
	return
}

// firstDiffering is the index of the first part of cur that is not the same
// part as in prev, or -1 when one is a prefix of the other.
func firstDiffering(prev, cur []transcript.Part) int {
	for i := 0; i < len(prev) && i < len(cur); i++ {
		if prev[i].Label != cur[i].Label || prev[i].Tokens != cur[i].Tokens {
			return i
		}
	}
	return -1
}

func partsOf(r loop.Record) ([]transcript.Part, bool) {
	if r.Usage == nil || r.Usage.Session == "" {
		return nil, false
	}
	c, err := openTranscript(r.Usage.Session)
	return c.Parts, err == nil
}

// comparison is the comparison page: the chosen iteration against the one
// before it. The totals are exact; the differing part is an estimate.
func comparison(records []loop.Record, chosen, width int) []string {
	if chosen == 0 {
		return []string{mutedStyle.Render(fit("the first iteration has none before it to compare with", width))}
	}
	prevR, curR := records[chosen-1], records[chosen]
	prev, cur := rowOf(prevR), rowOf(curR)
	if !prev.ok || !cur.ok {
		return []string{mutedStyle.Render(fit("token usage was not recorded for both iterations", width))}
	}
	reused, added, changed := reuse(prev, cur)
	lines := []string{
		fit(fmt.Sprintf("iteration %d against %d (exact)", curR.Iteration, prevR.Iteration), width),
		fit(fmt.Sprintf("  reused  %7s  %3d%% of this context", compact(reused), percent(reused, int(cur.context))), width),
		fit(fmt.Sprintf("  added   %7s", compact(added)), width),
		fit(fmt.Sprintf("  changed %7s  replaces earlier context that was not reused", compact(changed)), width),
	}
	if cur.read >= prev.read {
		return lines
	}
	lines = append(lines, warnStyle.Render(fit(fmt.Sprintf("cached prefix shrank: %s read, was %s", compact(int(cur.read)), compact(int(prev.read))), width)))
	pp, ok1 := partsOf(prevR)
	cp, ok2 := partsOf(curR)
	if !ok1 || !ok2 {
		return append(lines, mutedStyle.Render(fit("first differing part unavailable: a session transcript could not be read", width)))
	}
	if i := firstDiffering(pp, cp); i >= 0 {
		return append(lines, fit(fmt.Sprintf("first differing part: #%d %s (~%s, estimate)", i+1, trunc(cp[i].Label, 24), compact(cp[i].Tokens)), width))
	}
	return append(lines, mutedStyle.Render(fit("no differing part found: one context is a prefix of the other", width)))
}
