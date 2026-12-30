package presentation

import (
	"fmt"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/transcript"
)

// openTranscript reads the transcript of a session; tests replace it.
var openTranscript = func(session string) (transcript.Context, error) {
	return transcript.Open(workdir, session)
}

// cacheState is what happened to a stretch of context on its model call.
type cacheState int

const (
	stateRead cacheState = iota
	stateWrite
	stateFresh
)

var stateCells = [...]cell{readCell, writeCell, freshCell}

// statesOf lists the cache states a part spanning [start, end) tokens touches,
// given the exact boundaries: read tokens first, then write, then the rest.
func statesOf(start, end, read, write int) []cacheState {
	var out []cacheState
	for s, b := range [...][2]int{{0, read}, {read, read + write}, {read + write, 1 << 62}} {
		if start < b[1] && end > b[0] {
			out = append(out, cacheState(s))
		}
	}
	if len(out) == 0 {
		out = append(out, stateFresh)
	}
	return out
}

// contextMap is the map page: the chosen iteration's context from first token
// to last as a vertical bar, one row per part, shaded by cache state. The
// boundaries are exact; every part size is an estimate.
func contextMap(r loop.Record, width int) []string {
	t := rowOf(r)
	if !t.ok {
		return []string{mutedStyle.Render(fit("no token usage was recorded for this iteration", width))}
	}
	lines := []string{fit(fmt.Sprintf("iteration %d · context %s: %s read · %s write · %s new (exact)", r.Iteration, compact(int(t.context)), compact(int(t.read)), compact(int(t.write)), compact(int(t.uncached))), width)}
	var c transcript.Context
	err := errNoSession
	if r.Usage != nil && r.Usage.Session != "" {
		c, err = openTranscript(r.Usage.Session)
	}
	if err != nil {
		return append(lines, mutedStyle.Render(fit("parts unavailable: the session transcript could not be read", width)))
	}
	lines = append(lines, mutedStyle.Render(fit("█ cache read  ▒ cache write  ░ uncached · sizes marked ~ are estimates", width)))
	read, write := int(t.read), int(t.write)
	pos, markedRead, markedWrite := 0, read == 0, write == 0
	for _, p := range c.Parts {
		if !markedRead && pos >= read {
			markedRead = true
			lines = append(lines, mutedStyle.Render(fit("   ── cache boundary: "+compact(read)+" tokens read ──", width)))
		}
		if !markedWrite && pos >= read+write {
			markedWrite = true
			lines = append(lines, mutedStyle.Render(fit("   ── end of newly cached: "+compact(read+write)+" ──", width)))
		}
		states := statesOf(pos, pos+p.Tokens, read, write)
		var bar strings.Builder
		for _, s := range states {
			bar.WriteString(stateCells[s].style.Render(stateCells[s].glyph))
		}
		note := ""
		if len(states) > 1 {
			note = " split"
		}
		lines = append(lines, fit(fmt.Sprintf("%s%s %-16s ~%s%s", bar.String(), strings.Repeat(" ", 3-len(states)), trunc(p.Label, 16), compact(p.Tokens), note), width))
		pos += p.Tokens
	}
	return lines
}

type noSession struct{}

func (noSession) Error() string { return "no session recorded" }

var errNoSession error = noSession{}
