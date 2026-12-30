package prs

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeMerger struct {
	conflict map[string]bool
	calls    []string
}

func (m *fakeMerger) Default(context.Context) (string, error) { return "main", nil }
func (m *fakeMerger) MergeInto(_ context.Context, b, from string, _ Verifier) (Merged, error) {
	m.calls = append(m.calls, b+"<-"+from)
	if m.conflict[b] {
		return MergeCurrent, ErrConflict{Why: "conflict in " + b}
	}
	return MergeClean, nil
}

func raisedEntry(b, base string, at int) Entry {
	e := ent(b, base)
	e.Raised = time.Unix(100, 0)
	e.Queued = time.Unix(int64(at), 0)
	return e
}

func TestReflowInStackOrderStopsAtConflict(t *testing.T) {
	f := File{Entries: []Entry{raisedEntry("a", "main", 1), raisedEntry("b", "a", 2), raisedEntry("c", "b", 3), raisedEntry("d", "main", 4)}}
	m := &fakeMerger{conflict: map[string]bool{"b": true}}
	out := f.Reflow(context.Background(), nil, m, nil, "main", time.Unix(200, 0), nil, 0, 0)
	if got := len(m.calls); got != 3 || m.calls[0] != "a<-main" || m.calls[1] != "b<-a" || m.calls[2] != "d<-main" {
		t.Fatalf("calls = %v", m.calls)
	}
	if f.Entries[1].State != StateConflict || f.Entries[2].State != "" || len(out) != 3 {
		t.Fatalf("entries %+v out %+v", f.Entries, out)
	}
	if len(f.Entries[0].Reflows) != 1 {
		t.Fatal("clean reflow not recorded")
	}
}

func TestReflowMovesOntoDefaultWhenBaseMerged(t *testing.T) {
	f := File{Entries: []Entry{raisedEntry("a", "main", 1), raisedEntry("b", "a", 2)}}
	m := &fakeMerger{}
	f.Reflow(context.Background(), map[string]Remote{"a": {Merged: true}}, m, nil, "main", time.Unix(200, 0), nil, 0, 0)
	if len(m.calls) != 1 || m.calls[0] != "b<-main" || f.Entries[1].Base != "main" {
		t.Fatalf("calls %v base %s", m.calls, f.Entries[1].Base)
	}
}

func TestReflowSkipsUnraised(t *testing.T) {
	f := File{Entries: []Entry{ent("a", "main")}}
	m := &fakeMerger{}
	f.Reflow(context.Background(), nil, m, nil, "main", time.Now(), nil, 0, 0)
	if len(m.calls) != 0 {
		t.Fatalf("calls %v", m.calls)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", name+body)
}

func TestMergeIntoCleanPushesWithoutForceAndConflictChangesNothing(t *testing.T) {
	root := t.TempDir()
	origin := filepath.Join(root, "origin.git")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", origin)
	dir := filepath.Join(root, "w")
	gitIn(t, root, "clone", "-q", origin, dir)
	gitIn(t, dir, "checkout", "-q", "-b", "main")
	write(t, dir, "base", "1")
	gitIn(t, dir, "push", "-q", "origin", "main")
	gitIn(t, dir, "checkout", "-q", "-b", "a")
	write(t, dir, "f", "a1")
	gitIn(t, dir, "checkout", "-q", "-b", "b", "main")
	write(t, dir, "g", "b1")
	gitIn(t, dir, "push", "-q", "origin", "a", "b")
	gitIn(t, dir, "checkout", "-q", "a")
	write(t, dir, "h", "a2")
	gitIn(t, dir, "push", "-q", "origin", "a")
	gitIn(t, dir, "checkout", "-q", "main")
	g := Git{Dir: dir}
	ctx := context.Background()
	var verified string
	got, err := g.MergeInto(ctx, "b", "a", func(_ context.Context, rev string) error { verified = rev; return nil })
	if err != nil || got != MergeClean || verified == "" {
		t.Fatalf("got %v %v verified %q", got, err, verified)
	}
	if got, err := g.MergeInto(ctx, "b", "a", nil); err != nil || got != MergeCurrent {
		t.Fatalf("second = %v %v", got, err)
	}
	// Conflict: c and a both change f differently.
	gitIn(t, dir, "checkout", "-q", "-b", "c", "main")
	write(t, dir, "f", "c1")
	gitIn(t, dir, "push", "-q", "origin", "c")
	before := remoteTip(t, dir, "c")
	_, err = g.MergeInto(ctx, "c", "a", nil)
	if _, ok := err.(ErrConflict); !ok {
		t.Fatalf("err = %v", err)
	}
	if remoteTip(t, dir, "c") != before {
		t.Fatal("origin changed on conflict")
	}
	// A failing check is a conflict too.
	_, err = g.MergeInto(ctx, "b", "main", func(context.Context, string) error { return os.ErrInvalid })
	if err != nil {
		t.Fatalf("b already contains main: %v", err)
	}
}

func remoteTip(t *testing.T, dir, b string) string {
	t.Helper()
	cmd := exec.Command("git", "ls-remote", "origin", b)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

type fakeResolver struct {
	m     *fakeMerger
	fixAt int
	calls []Conflict
}

func (r *fakeResolver) Resolve(_ context.Context, c Conflict) error {
	r.calls = append(r.calls, c)
	if len(r.calls) == r.fixAt {
		delete(r.m.conflict, c.Branch)
	}
	return nil
}

func TestReflowAgentResolvesConflictThenResumes(t *testing.T) {
	f := File{Entries: []Entry{raisedEntry("a", "main", 1), raisedEntry("b", "a", 2)}}
	m := &fakeMerger{conflict: map[string]bool{"a": true}}
	r := &fakeResolver{m: m, fixAt: 1}
	f.Reflow(context.Background(), nil, m, nil, "main", time.Unix(200, 0), r, 2, 0)
	if len(r.calls) != 1 || r.calls[0].Branch != "a" || f.Entries[0].State != "" || f.Entries[0].Resolves != 0 {
		t.Fatalf("calls %+v entry %+v", r.calls, f.Entries[0])
	}
	if got := m.calls[len(m.calls)-1]; got != "b<-a" {
		t.Fatalf("reflow did not resume: %v", m.calls)
	}
}

func TestReflowAgentGivesUpAfterAttempts(t *testing.T) {
	f := File{Entries: []Entry{raisedEntry("a", "main", 1), raisedEntry("b", "a", 2)}}
	m := &fakeMerger{conflict: map[string]bool{"a": true}}
	r := &fakeResolver{m: m}
	f.Reflow(context.Background(), nil, m, nil, "main", time.Unix(200, 0), r, 2, 0)
	if len(r.calls) != 2 || f.Entries[0].State != StateNeedsEngineer || f.Entries[1].State != "" {
		t.Fatalf("calls %d entries %+v", len(r.calls), f.Entries)
	}
}

type sizedMerger struct {
	fakeMerger
	n int
}

func (m *sizedMerger) Rework(context.Context, string, string) (int, error) { return m.n, nil }

func TestReflowHoldsLargeUnsupportedRework(t *testing.T) {
	f := File{Entries: []Entry{raisedEntry("a", "main", 1), raisedEntry("b", "a", 2)}}
	m := &sizedMerger{n: 600}
	f.Reflow(context.Background(), nil, m, nil, "main", time.Unix(200, 0), nil, 0, 500)
	if f.Entries[1].State != StateNeedsEngineer || f.Entries[1].Reason == "" {
		t.Fatalf("entry %+v", f.Entries[1])
	}
	for _, c := range m.calls {
		if c == "b<-a" {
			t.Fatalf("merged held change: %v", m.calls)
		}
	}
}

func TestReflowRespectsThresholdSupportAndAnswer(t *testing.T) {
	run := func(n int, mod func(*File)) Entry {
		f := File{Entries: []Entry{raisedEntry("a", "main", 1), raisedEntry("b", "a", 2)}}
		mod(&f)
		f.Reflow(context.Background(), nil, &sizedMerger{n: n}, nil, "main", time.Unix(200, 0), nil, 0, 500)
		return f.Entries[1]
	}
	none := func(*File) {}
	if e := run(500, none); e.State != "" {
		t.Fatalf("at threshold held: %+v", e)
	}
	supported := func(f *File) {
		f.Entries[0].Changes = []Change{{Kind: ChangePushed, At: time.Unix(10, 0)}, {Kind: ChangeComment, At: time.Unix(11, 0)}}
	}
	if e := run(900, supported); e.State != "" {
		t.Fatalf("supported change held: %+v", e)
	}
	answered := func(f *File) { f.Entries[1].Answered = true }
	if e := run(900, answered); e.State != "" || e.Answered {
		t.Fatalf("answered change held: %+v", e)
	}
}

func TestLogReflowsAppendsOneLineEach(t *testing.T) {
	dir := t.TempDir()
	r := &Raiser{Store: Store{Path: dir + "/prs.json"}, Now: func() time.Time { return time.Unix(300, 0) }}
	f := &File{Entries: []Entry{raisedEntry("a", "main", 1)}}
	r.logReflows(f, []Reflowed{{Branch: "a", From: "main", Clean: true}, {Branch: "b", From: "a", Why: "conflicts"}})
	data, err := os.ReadFile(dir + "/" + LogName)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], "a <- main clean") || !strings.Contains(lines[1], "stopped: conflicts") {
		t.Fatalf("log = %q", data)
	}
}
