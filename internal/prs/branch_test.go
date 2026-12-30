package prs

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

func sha(t *testing.T, g Git, rev string) string {
	t.Helper()
	out, err := g.run(context.Background(), "rev-parse", rev)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestAdvanceStartsTheNextBranchOnlyWhenTheCurrentOneIsQueued(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	size := config.DefaultPRs().Size
	store := NewStore(t.TempDir())
	commit(t, g, "a.txt", 30)
	if name, err := g.Advance(ctx, store, size, "Danger Log"); err != nil || name != "" {
		t.Fatalf("an unqueued branch advanced: %q, %v", name, err)
	}
	if err := store.Update(func(f *File) error { return f.Queue(Entry{Branch: "work", Base: "main"}) }); err != nil {
		t.Fatal(err)
	}
	name, err := g.Advance(ctx, store, size, "Danger Log")
	if err != nil || name != "pr/02-danger-log" {
		t.Fatalf("%q, %v", name, err)
	}
	w, err := g.Working(ctx, store, size)
	if err != nil || w.Branch != name || w.Base != "work" || w.Size != 0 || w.Queued {
		t.Fatalf("after advancing: %+v, %v", w, err)
	}
	if again, err := g.Advance(ctx, store, size, "Danger Log"); err != nil || again != "" {
		t.Fatalf("advanced twice: %q, %v", again, err)
	}
}

func TestAdvanceSkipsNamesThatExist(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	store := NewStore(t.TempDir())
	if _, err := g.run(ctx, "branch", "pr/02-spec"); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(f *File) error { return f.Queue(Entry{Branch: "work", Base: "main"}) }); err != nil {
		t.Fatal(err)
	}
	if name, err := g.Advance(ctx, store, config.DefaultPRs().Size, "spec"); err != nil || name != "pr/03-spec" {
		t.Fatalf("%q, %v", name, err)
	}
}

func TestSplitAtCutsWhereTheReviewSaidAndKeepsTheOriginalBranch(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	commit(t, g, "a", 80)
	a := sha(t, g, "HEAD")
	commit(t, g, "b", 60)
	b := sha(t, g, "HEAD")
	commit(t, g, "c", 50)
	e := Entry{Branch: "work", Base: "main", Spec: "demo", Title: "T"}
	var verified []string
	verify := func(_ context.Context, rev string) error { verified = append(verified, rev); return nil }
	got, err := g.SplitAt(ctx, e, []Cut{{"One", a}, {"Two", b[:10]}, {"Three", "ignored"}}, config.Size{Max: 200, Target: 100}, verify, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct{ branch, base, title string }{
		{"work-part1", "main", "One"}, {"work-part2", "work-part1", "Two"}, {"work", "work-part2", "Three"},
	}
	for i, w := range want {
		if got[i].Branch != w.branch || got[i].Base != w.base || got[i].Title != w.title || !got[i].Split || got[i].Spec != "demo" {
			t.Errorf("unit %d: %+v, want %+v", i+1, got[i], w)
		}
	}
	if sha(t, g, "work-part1") != a || sha(t, g, "work-part2") != b || len(verified) != 3 {
		t.Errorf("part branches %s %s, verified %v", sha(t, g, "work-part1"), sha(t, g, "work-part2"), verified)
	}
}

func TestSplitAtRefusesBadProposals(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	commit(t, g, "a", 80)
	a := sha(t, g, "HEAD")
	commit(t, g, "b", 150)
	b := sha(t, g, "HEAD")
	commit(t, g, "c", 50)
	tip := sha(t, g, "HEAD")
	e := Entry{Branch: "work", Base: "main"}
	size := config.Size{Max: 200}
	bad := errors.New("make test: FAIL")
	for name, c := range map[string]struct {
		cuts   []Cut
		verify Verifier
		max    int
		want   string
	}{
		"one unit":       {[]Cut{{"x", a}}, okVerify, 3, "between 2 and 3"},
		"too many":       {[]Cut{{"x", a}, {"y", b}, {"z", tip}, {"w", tip}}, okVerify, 3, "between 2 and 3"},
		"not a commit":   {[]Cut{{"x", "nonsense"}, {"y", tip}}, okVerify, 3, "not a commit"},
		"out of order":   {[]Cut{{"x", b}, {"y", a}, {"z", tip}}, okVerify, 3, "not after the unit before"},
		"cut at the tip": {[]Cut{{"x", tip}, {"y", tip}}, okVerify, 3, "leaving nothing"},
		"unit too large": {[]Cut{{"x", b}, {"y", tip}}, okVerify, 3, "unit 1 is 230 lines"},
		"failing checks": {[]Cut{{"x", a}, {"y", tip}}, func(context.Context, string) error { return bad }, 3, "unit 1 does not pass"},
	} {
		if _, err := g.SplitAt(ctx, e, c.cuts, size, c.verify, c.max); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", "work-part1"); err == nil {
		t.Error("a refused split left a branch behind")
	}
}

func TestSubmitQueuesWholeOrInUnits(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	size := config.Size{Max: 200, Target: 100}
	store := NewStore(t.TempDir())
	commit(t, g, "a", 60)
	a := sha(t, g, "HEAD")
	commit(t, g, "b", 60)
	prot := []string{"main", "master"}
	if err := g.Submit(ctx, store, size, okVerify, 3, prot, Submission{Spec: "demo", Title: "demo: Both", Parts: []Cut{{"demo: A", a}, {"demo: B", ""}}}); err != nil {
		t.Fatal(err)
	}
	f, err := store.Load()
	if err != nil || len(f.Entries) != 2 || f.Entries[0].Title != "demo: A" || f.Entries[1].Branch != "demo-both" || f.Entries[1].Base != "demo-both-part1" || f.Entries[0].State != StateQueued {
		t.Fatalf("%+v, %v", f, err)
	}
	if err := g.Submit(ctx, store, size, okVerify, 3, prot, Submission{Spec: "demo", Title: "again"}); err == nil || !strings.Contains(err.Error(), "already queued") {
		t.Errorf("queued twice: %v", err)
	}
}

func TestSubmitRefusesProtectedAndBaseBranches(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	if _, err := g.run(ctx, "checkout", "-q", "main"); err != nil {
		t.Fatal(err)
	}
	err := g.Submit(ctx, NewStore(t.TempDir()), config.DefaultPRs().Size, okVerify, 3, []string{"main"}, Submission{Spec: "d", Title: "t"})
	if err == nil || !strings.Contains(err.Error(), "cannot be queued") {
		t.Errorf("%v", err)
	}
}

func TestAdvanceLeavesAnUnmeasurableRepositoryAlone(t *testing.T) {
	g := Git{Dir: t.TempDir()}
	if name, err := g.Advance(context.Background(), NewStore(t.TempDir()), config.DefaultPRs().Size, "spec"); err != nil || name != "" {
		t.Errorf("%q, %v", name, err)
	}
}

func TestAdvanceStartsFromTheFurthestBranchWhateverIsCheckedOut(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	size := config.DefaultPRs().Size
	store := NewStore(t.TempDir())
	commit(t, g, "a.txt", 30)
	if _, err := g.run(ctx, "branch", "top"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.run(ctx, "switch", "--quiet", "-c", "other", "main"); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(f *File) error {
		if err := f.Queue(Entry{Branch: "work", Base: "main", Queued: nowFunc()}); err != nil {
			return err
		}
		return f.Queue(Entry{Branch: "top", Base: "work", Queued: nowFunc()})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := g.run(ctx, "switch", "--quiet", "work"); err != nil {
		t.Fatal(err)
	}
	name, err := g.Advance(ctx, store, size, "spec")
	if err != nil || name == "" {
		t.Fatalf("%q, %v", name, err)
	}
	if sha(t, g, name) != sha(t, g, "top") {
		t.Fatal("the new branch did not start at the furthest branch")
	}
}

func TestRenameDerivesUniqueNameFromTitle(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	if _, err := g.run(ctx, "branch", "demo-thing", "HEAD"); err != nil {
		t.Fatal(err)
	}
	name, err := g.rename(ctx, "work", "Demo: Thing!")
	if err != nil || name != "demo-thing-2" {
		t.Fatalf("%q, %v", name, err)
	}
	if !g.exists(ctx, "refs/heads/demo-thing-2") || g.exists(ctx, "refs/heads/work") {
		t.Error("branch not renamed")
	}
	if n, err := g.rename(ctx, "demo-thing-2", "!!!"); err != nil || n != "demo-thing-2" {
		t.Errorf("untitled: %q, %v", n, err)
	}
}
