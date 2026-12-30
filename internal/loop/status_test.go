package loop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeSpec(t *testing.T, s Spec, state, tasks string) {
	t.Helper()
	path := filepath.Join(s.Root, filepath.FromSlash(s.Path()))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	text := "# Spec\n\n**State:** " + state + "\n\n## Requirements\n\n- [P] T9 — not a task here\n\n## Tasks\n\n" + tasks + "\n\n## Outcomes\n\n- [X] T8 — nor here\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestReadExtractsStateTasksAndMarkers(t *testing.T) {
	s := Spec{Root: t.TempDir(), Name: "demo"}
	writeSpec(t, s, "In progress", strings.Join([]string{
		"- [X] T1 — Done.",
		"- [P] T2 — Underway, mentions T7.",
		"- [C] [T3 — Linked](./tasks/t3.md)",
		"* [x] **T4** — Bold, lower case marker",
		"  - [ ] T10: nested",
		"- [ ] no identifier",
		"- not a task",
		"### Later",
		"- [ ] T5a — Under a subheading",
	}, "\r\n"))
	doc, err := s.Read()
	if err != nil {
		t.Fatal(err)
	}
	want := []Task{
		{"T1", "[X]"}, {"T2", "[P]"}, {"T3", "[C]"}, {"T4", "[X]"},
		{"T10", "[ ]"}, {"", "[ ]"}, {"T5a", "[ ]"},
	}
	if doc.State != "In progress" || !slices.Equal(doc.Tasks, want) {
		t.Errorf("%q %v", doc.State, doc.Tasks)
	}
}

func TestAttribution(t *testing.T) {
	// doc builds tasks T1, T2 and so on from their markers.
	doc := func(state string, markers ...string) Document {
		d := Document{State: state}
		for i, m := range markers {
			d.Tasks = append(d.Tasks, Task{ID: "T" + string(rune('1'+i)), Marker: "[" + m + "]"})
		}
		return d
	}
	report := func(outcome Outcome, task string) *Report { return &Report{Outcome: outcome, Task: task} }
	const open, busy = "In progress", "P"
	tests := []struct {
		name          string
		before, after Document
		report        *Report
		worked        string
		disagreement  string
	}{
		{"the report names the task underway", doc(open, busy), doc(open, "C"), report(Progress, "T1"), "T1", ""},
		{"a task finished in the iteration", doc(open, "C", busy), doc(open, "X", busy), report(Progress, "T1"), "T1", ""},
		{"one of several underway", doc(open, busy, busy), doc(open, busy, busy), report(Progress, "T2"), "T2", ""},
		{"the report names a task not underway", doc(open, "X", " "), doc(open, "X", busy), report(Progress, "T1"), "T2", "names task T1 but spec.md shows T2"},
		{"the report names an unknown task", doc(open, " "), doc(open, " "), report(Progress, "T9"), "", "names task T9 but spec.md shows no task"},
		{"the report names a task only just listed", doc(open), doc(open, busy, " "), report(Progress, "T2"), "T1", "names task T2 but spec.md shows T1"},
		{"the report names none", doc(open, " "), doc(open, busy), report(Progress, ""), "T1", ""},
		{"no report, a task in progress", doc(open, " ", "C"), doc(open, busy, "C"), nil, "T1", ""},
		{"no report, a task finished", doc(open, " ", " "), doc(open, " ", "X"), nil, "T2", ""},
		{"no report keeps the task from the start", doc(open, "C", busy), doc(open, "C", busy), nil, "T2", ""},
		{"finished one while another waits", doc(open, "C", busy), doc(open, "X", busy), nil, "T1", ""},
		{"a task only added to the list", doc(open, busy), doc(open, busy, " "), nil, "T1", ""},
		{"complete claimed early", doc(open, busy), doc(open, busy), report(Complete, "T1"), "T1", "says complete but the spec is In progress"},
		{"complete not claimed", doc(open, busy), doc("Complete", "X"), report(Progress, "T1"), "T1", "says progress but the spec is Complete"},
		{"complete", doc(open, "C"), doc("Complete", "X"), report(Complete, "T1"), "T1", ""},
	}
	for _, tt := range tests {
		worked, disagreement := attribute(tt.before, tt.after, tt.report, KindWork)
		if worked != tt.worked || (tt.disagreement == "") != (disagreement == "") || !strings.Contains(disagreement, tt.disagreement) {
			t.Errorf("%s: %q, %q", tt.name, worked, disagreement)
		}
	}
}

func TestHistoryTotalsTheSpecsRecords(t *testing.T) {
	s := Spec{Root: t.TempDir(), Name: "demo"}
	if h, err := readHistory(s); err != nil || h.elapsed != 0 {
		t.Fatalf("with no log: %+v, %v", h, err)
	}
	at := time.Unix(0, 0).UTC()
	record := func(spec, task string, took time.Duration) {
		t.Helper()
		if err := appendRecord(s.Root, Record{Spec: spec, Worked: task, Started: at, Ended: at.Add(took)}); err != nil {
			t.Fatal(err)
		}
	}
	record("demo", "T1", time.Minute)
	record("other", "T1", time.Hour)
	record("demo", "", time.Second)
	record("demo", "T1", 2*time.Minute)
	record("demo", "T2", -time.Minute) // the clock was set back
	f, err := os.OpenFile(LogPath(s.Root), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"spec":"demo","wor`) // cut short by a crash
	_ = f.Close()
	h, err := readHistory(s)
	if err != nil {
		t.Fatal(err)
	}
	if h.elapsed != 3*time.Minute+time.Second || h.tasks["T1"] != (tally{2, 3 * time.Minute}) || h.tasks["T2"] != (tally{1, 0}) {
		t.Errorf("%+v", h)
	}
}

func TestHeaderMovesToTheTaskTakenUpWhileAnotherWaits(t *testing.T) {
	s := Spec{Root: t.TempDir(), Name: "demo"}
	writeSpec(t, s, "In progress", "- [ ] T1 — a\n- [ ] T2 — b")
	sessions := []string{"- [C] T1 — a\n- [ ] T2 — b", "- [C] T1 — a\n- [P] T2 — b"}
	var watches []func(time.Time) Status
	var during []string
	engine := Engine{
		Spec: s, Limit: 2,
		Agent: AgentFunc(func(context.Context, string) (json.RawMessage, error) {
			writeSpec(t, s, "In progress", sessions[len(during)])
			during = append(during, watches[len(watches)-1](time.Now()).Task)
			return json.RawMessage(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"worked"}`), nil
		}),
		Started: func(w func(time.Time) Status) { watches = append(watches, w) },
	}
	if _, err := engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(during, []string{"T1", "T2"}) {
		t.Errorf("shown during each iteration: %v", during)
	}
	// The display may ask while the run records the iteration, so what it asks
	// must not share the run's totals.
	if attempts := watches[1](time.Now()).Attempts; attempts != 1 {
		t.Errorf("the second iteration's header counts later records: attempt %d", attempts)
	}
}

func TestStatusFollowsTheTaskAndContinuesFromEarlierRuns(t *testing.T) {
	s := Spec{Root: t.TempDir(), Name: "demo"}
	writeSpec(t, s, "In progress", "- [ ] T1 — a\n- [ ] T2 — b")
	var during, after []Status
	var tasks []string // what spec.md is given by each session in turn
	var watch func(time.Time) Status
	engine := Engine{
		Spec: s, Limit: 2,
		Agent: AgentFunc(func(context.Context, string) (json.RawMessage, error) {
			before := watch(time.Now())
			writeSpec(t, s, "In progress", tasks[0])
			tasks = tasks[1:]
			// An hour on, as the header would ask.
			during = append(during, before, watch(time.Now().Add(time.Hour)))
			time.Sleep(10 * time.Millisecond)
			return json.RawMessage(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"worked"}`), nil
		}),
		Started: func(w func(time.Time) Status) { watch = w },
		Ended:   func(_ Record, status Status) { after = append(after, status) },
	}
	run := func(scripted ...string) {
		t.Helper()
		during, after, tasks = nil, nil, scripted
		if _, err := engine.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	run("- [P] T1 — a\n- [ ] T2 — b", "- [C] T1 — a\n- [ ] T2 — b")
	// Before the session takes up a task there is none to show.
	if first := during[0]; first.Task != "" || first.Attempts != 0 || first.Iteration != 1 || first.Limit != 2 {
		t.Errorf("at the start: %+v", first)
	}
	if on := during[1]; on.Task != "T1" || on.Attempts != 1 || on.TaskElapsed < time.Hour || on.SpecElapsed < time.Hour {
		t.Errorf("once taken up: %+v", on)
	}
	if on := during[2]; on.Task != "T1" || on.Attempts != 2 || on.TaskElapsed < after[0].TaskElapsed {
		t.Errorf("second iteration: %+v", on)
	}
	if after[1].Task != "T1" || after[1].Attempts != 2 || after[1].TaskElapsed < 20*time.Millisecond {
		t.Errorf("after two iterations: %+v", after[1])
	}
	spent := after[1]

	// A later run carries on; a new task starts from nothing.
	run("- [X] T1 — a\n- [P] T2 — b", "- [X] T1 — a\n- [X] T2 — b")
	if first := during[0]; first.Task != "T1" || first.Attempts != 3 || first.TaskElapsed < spent.TaskElapsed || first.SpecElapsed < spent.SpecElapsed {
		t.Errorf("at the start of the next run: %+v", first)
	}
	if on := during[1]; on.Task != "T2" || on.Attempts != 1 || on.TaskElapsed != on.SpecElapsed-spent.SpecElapsed {
		t.Errorf("a new task: %+v", on)
	}
	// The task just finished is still shown, with what it took.
	if after[1].Task != "T2" || after[1].Attempts != 2 || after[1].SpecElapsed <= spent.SpecElapsed {
		t.Errorf("at the end: %+v", after[1])
	}
}

func TestAReviewsOutcomeIsNotComparedWithTheSpecState(t *testing.T) {
	complete := Document{State: "Complete", Tasks: []Task{{ID: "T1", Marker: "[X]"}}}
	open := Document{State: "In progress", Tasks: []Task{{ID: "T1", Marker: "[P]"}}}
	for _, kind := range []Kind{KindReview, KindFix, KindRework} {
		if _, d := attribute(complete, complete, &Report{Outcome: Progress}, kind); d != "" {
			t.Errorf("%q, progress on a Complete spec: %s", kind, d)
		}
		if _, d := attribute(open, open, &Report{Outcome: Complete}, kind); d != "" {
			t.Errorf("%q, complete on an open spec: %s", kind, d)
		}
	}
	if _, d := attribute(complete, complete, &Report{Outcome: Progress}, KindWork); d == "" {
		t.Error("a work iteration's disagreement is no longer reported")
	}
}
