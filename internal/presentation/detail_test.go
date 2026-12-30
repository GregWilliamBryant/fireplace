package presentation

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/transcript"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

func press(d detail, count int, keys ...string) detail {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		}
		d, _ = d.onKey(msg, count)
	}
	return d
}

func TestDetailOpensClosesAndCyclesPages(t *testing.T) {
	d := press(detail{}, 3, "c")
	if !d.open || d.chosen != 2 {
		t.Fatalf("c should open on the latest iteration: %+v", d)
	}
	if d = press(d, 3, "left"); d.page != 2 {
		t.Fatalf("left from first page should wrap to last: %+v", d)
	}
	if d = press(d, 3, "right"); d.page != 0 {
		t.Fatalf("right from last page should wrap to first: %+v", d)
	}
	if d = press(d, 3, "esc"); d.open {
		t.Fatal("esc should close")
	}
	if d = press(d, 3, "c", "c"); d.open {
		t.Fatal("c should close an open detail mode")
	}
}

func TestDetailKeysPassThroughWhileClosed(t *testing.T) {
	if _, handled := (detail{}).onKey(tea.KeyMsg{Type: tea.KeyLeft}, 1); handled {
		t.Fatal("closed detail mode must not take other keys")
	}
}

func TestDetailScrollsTallPage(t *testing.T) {
	body := []string{"a", "b", "c", "d", "e"}
	rows := detail{open: true, scroll: 99}.view(body, 40, 5)
	if len(rows) != 5 || rows[1] != "c" {
		t.Fatalf("scroll should clamp to the last full window: %q", rows)
	}
}

func TestIterationTableMarksHitRateDrop(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	rec := func(i int, in, read, write int64) loop.Record {
		return loop.Record{Spec: "s", Iteration: i, Worked: "T1", Usage: &usage.Measurement{Spend: usage.Spend{Input: n(in), CacheRead: n(read), CacheWrite: n(write)}}}
	}
	records := []loop.Record{rec(1, 100, 0, 900), rec(2, 100, 800, 100), rec(3, 500, 400, 100), {Spec: "s", Iteration: 4}}
	lines := iterationTable(records, 2, 100)
	if len(lines) != 6 {
		t.Fatalf("want header, 4 rows and key, got %d", len(lines))
	}
	if strings.Contains(lines[1], "▼") || strings.Contains(lines[2], "▼") || !strings.Contains(lines[3], "▼") {
		t.Fatalf("only iteration 3 fell:\n%s", strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[2], "80%") || !strings.Contains(lines[4], "—") {
		t.Fatalf("want 80%% hit and a dash for missing usage:\n%s", strings.Join(lines, "\n"))
	}
}

func TestBrowserStaysOpenAndQuits(t *testing.T) {
	b := newBrowser([]loop.Record{{Iteration: 1}, {Iteration: 2}})
	m, _ := b.Update(tea.KeyMsg{Type: tea.KeyRight})
	if got := m.(browser).detail.page; got != 1 {
		t.Fatalf("page = %d, want 1", got)
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")}); cmd == nil {
		t.Fatal("q did not quit")
	}
}

func TestContextMapShowsBoundaryAndSplit(t *testing.T) {
	orig := openTranscript
	openTranscript = func(string) (transcript.Context, error) {
		return transcript.Context{Parts: []transcript.Part{{Label: "system", Tokens: 60}, {Label: "user", Tokens: 60}, {Label: "assistant", Tokens: 80}}}, nil
	}
	defer func() { openTranscript = orig }()
	read, write, in := int64(100), int64(50), int64(50)
	r := loop.Record{Iteration: 3, Usage: &usage.Measurement{Session: "s", Spend: usage.Spend{CacheRead: &read, CacheWrite: &write, Input: &in}}}
	out := strings.Join(contextMap(r, 100), "\n")
	for _, want := range []string{"cache boundary", "split", "~60", "(exact)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	r.Usage.Session = ""
	if out := strings.Join(contextMap(r, 100), "\n"); !strings.Contains(out, "parts unavailable") {
		t.Errorf("want unavailable, got:\n%s", out)
	}
}

func TestComparisonReusedAddedChangedAndFirstDiff(t *testing.T) {
	orig := openTranscript
	openTranscript = func(id string) (transcript.Context, error) {
		if id == "a" {
			return transcript.Context{Parts: []transcript.Part{{Label: "system", Tokens: 50}, {Label: "memory", Tokens: 50}}}, nil
		}
		return transcript.Context{Parts: []transcript.Part{{Label: "system", Tokens: 50}, {Label: "memory", Tokens: 70}}}, nil
	}
	defer func() { openTranscript = orig }()
	rec := func(n int, s string, read, write, in int64) loop.Record {
		return loop.Record{Iteration: n, Usage: &usage.Measurement{Session: s, Spend: usage.Spend{CacheRead: &read, CacheWrite: &write, Input: &in}}}
	}
	recs := []loop.Record{rec(1, "a", 100, 0, 0), rec(2, "b", 50, 20, 30)}
	out := strings.Join(comparison(recs, 1, 100), "\n")
	for _, want := range []string{"reused", "added", "changed", "first differing part: #2 memory"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	r, a, c := reuse(tableRow{context: 100}, tableRow{context: 100, read: 50})
	if r != 50 || a != 0 || c != 50 {
		t.Errorf("reuse = %d %d %d", r, a, c)
	}
	if out := comparison(recs, 0, 100); len(out) != 1 {
		t.Errorf("first iteration: %v", out)
	}
}
