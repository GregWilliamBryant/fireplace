package loop_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// autoRun runs Auto over root with a fake agent: each spec's step says how each
// of its iterations goes, and "complete" is what a spec without one does.
type autoRun struct {
	t      *testing.T
	root   string
	steps  map[string]string
	dirty  []string // what Changes finds once a step has left something
	ran    []string
	cancel context.CancelFunc
}

func (r *autoRun) run() loop.AutoReport {
	r.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.cancel = cancel
	auto := loop.Auto{
		Root:    r.root,
		Changes: func(context.Context) ([]string, error) { return r.dirty, nil },
		Chosen:  func(c loop.Choice) { r.ran = append(r.ran, c.Name) },
		Deliver: func(ctx context.Context, spec loop.Spec) (loop.Result, error) {
			agent := loop.AgentFunc(func(ctx context.Context, _ string) (json.RawMessage, error) {
				report := `{"schema_version":1,"outcome":"progress","markers":[],"summary":"worked"}`
				switch r.steps[spec.Name] {
				case "", "complete":
					addSpec(r.t, r.root, spec.Name, "Complete", "")
				case "complete-and-add":
					addSpec(r.t, r.root, spec.Name, "Complete", "")
					addSpec(r.t, r.root, "new", "Todo", "")
				case "complete-then-interrupt":
					addSpec(r.t, r.root, spec.Name, "Complete", "")
					r.cancel()
				case "blocked":
					report = `{"schema_version":1,"outcome":"needs-direction","markers":[],"summary":"stuck","reason":"which database?"}`
				case "dirty":
					r.dirty = []string{"main.go"}
				case "crash":
					return nil, errors.New("boom")
				case "interrupt":
					r.cancel()
					return nil, ctx.Err()
				}
				return json.RawMessage(report), nil
			})
			return loop.Engine{Spec: spec, Limit: 2, Agent: agent}.Run(ctx)
		},
	}
	report, err := auto.Run(ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	return report
}

func newAutoRun(t *testing.T, names ...string) *autoRun {
	r := &autoRun{t: t, root: t.TempDir(), steps: map[string]string{}}
	for _, name := range names {
		addSpec(t, r.root, name, "Todo", "")
	}
	return r
}

func endings(r loop.AutoReport) string {
	var got []string
	for _, a := range r.Attempts {
		got = append(got, a.Spec+"="+string(a.Ending))
	}
	return strings.Join(got, " ")
}

func skips(r loop.AutoReport) map[string]string {
	got := map[string]string{}
	for _, s := range r.NotAttempted {
		got[s.Name] = s.Reason
	}
	return got
}

func TestAutoRunsEachSpecThatExistedAtTheStart(t *testing.T) {
	r := newAutoRun(t, "a", "b")
	addSpec(t, r.root, "a", "Todo", "**After:** b")
	r.steps["b"] = "complete-and-add"
	report := r.run()
	if got := endings(report); got != "b=complete a=complete" || !report.OK {
		t.Errorf("%s ok=%v", got, report.OK)
	}
	if got := skips(report)["new"]; got != "created after the run started" {
		t.Errorf("new: %q", got)
	}
}

func TestAutoMovesOnFromASpecItCannotFinish(t *testing.T) {
	r := newAutoRun(t, "a", "b", "c", "d")
	addSpec(t, r.root, "d", "Todo", "**After:** a")
	r.steps["a"], r.steps["b"] = "blocked", "progress"
	report := r.run()
	if got := endings(report); got != "a=needs-direction b=limit c=complete" || report.OK {
		t.Errorf("%s ok=%v", got, report.OK)
	}
	if a := report.Attempts[0]; a.Detail != "which database?" || a.Iterations != 1 {
		t.Errorf("%+v", a)
	}
	if got := skips(report)["d"]; got != "waits for a, which is not Complete" {
		t.Errorf("d: %q", got)
	}
}

func TestAutoEndsAfterTwoFailuresInSuccession(t *testing.T) {
	r := newAutoRun(t, "a", "b", "c", "d", "e")
	r.steps["a"], r.steps["c"], r.steps["d"] = "crash", "crash", "crash"
	report := r.run()
	if got := endings(report); got != "a=failed b=complete c=failed d=failed" || report.OK {
		t.Errorf("%s ok=%v", got, report.OK)
	}
	if got := skips(report)["e"]; !strings.Contains(got, "2 specs in succession ended as failed") {
		t.Errorf("e: %q", got)
	}
}

func TestAutoStopsAtUncommittedChanges(t *testing.T) {
	r := newAutoRun(t, "a", "b")
	r.steps["a"] = "dirty"
	report := r.run()
	if got := endings(report); got != "a=limit" || report.OK || !slices.Equal(report.Changed, []string{"main.go"}) {
		t.Errorf("%s ok=%v %v", got, report.OK, report.Changed)
	}
	if !strings.Contains(report.Stopped, "a left uncommitted changes") {
		t.Errorf("stopped: %q", report.Stopped)
	}
	r.ran = nil
	if report = r.run(); len(r.ran) != 0 || report.OK || len(report.Changed) != 1 || len(report.NotAttempted) != 2 {
		t.Errorf("a dirty start ran %v: %+v", r.ran, report)
	}
}

func TestAutoStartsNothingAfterAnInterrupt(t *testing.T) {
	r := newAutoRun(t, "a", "b")
	r.steps["a"] = "interrupt"
	report := r.run()
	if got := endings(report); got != "a=interrupted" || report.OK || report.Stopped != "interrupted" {
		t.Errorf("%s ok=%v %q", got, report.OK, report.Stopped)
	}
}

func TestAutoIsNotOKIfInterruptedBeforeASpecItUnblocked(t *testing.T) {
	r := newAutoRun(t, "a", "b")
	addSpec(t, r.root, "b", "Todo", "**After:** a")
	r.steps["a"] = "complete-then-interrupt"
	report := r.run()
	if got := endings(report); got != "a=complete" || report.OK {
		t.Errorf("%s ok=%v", got, report.OK)
	}
}

func TestAutoIsOKWithNothingToDo(t *testing.T) {
	r := newAutoRun(t)
	addSpec(t, r.root, "a", "Complete", "")
	addSpec(t, r.root, "b", "Todo", "**After:** nowhere")
	if report := r.run(); !report.OK || len(report.Attempts) != 0 || len(report.NotAttempted) != 1 {
		t.Errorf("%+v", report)
	}
}

func TestChangesListsThePathsNotCommitted(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	root := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	if _, err := loop.Changes(context.Background(), root); err == nil {
		t.Error("a folder that is not a repository was taken to be clean")
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q")
	write(t, root, "old name", "content\n")
	git("add", ".")
	git("commit", "-qm", "one")
	write(t, root, ".local/tools/fireplace/loop.jsonl", "{}\n")
	if got, err := loop.Changes(context.Background(), root); err != nil || len(got) != 0 {
		t.Fatalf("clean: %q %v", got, err)
	}
	git("mv", "old name", "new name")
	write(t, root, "dir/untracked", "")
	got, err := loop.Changes(context.Background(), root)
	if err != nil || !slices.Equal(got, []string{"new name", "dir/untracked"}) {
		t.Errorf("%q %v", got, err)
	}
	if err := os.RemoveAll(filepath.Join(root, "dir")); err != nil {
		t.Fatal(err)
	}
}
