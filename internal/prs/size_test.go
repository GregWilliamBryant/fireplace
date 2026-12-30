package prs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

func repo(t *testing.T) Git {
	t.Helper()
	dir := t.TempDir()
	g := Git{Dir: dir}
	sh := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	sh("init", "-q", "-b", "main")
	sh("commit", "-q", "--allow-empty", "-m", "root")
	sh("checkout", "-q", "-b", "work")
	return g
}

func commit(t *testing.T, g Git, name string, lines int) {
	t.Helper()
	p := filepath.Join(g.Dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Repeat("x\n", lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, a := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-q", "-m", name}} {
		cmd := exec.Command("git", a...)
		cmd.Dir = g.Dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
	}
}

func TestSizeCountsAddedAndDeletedAndExcludes(t *testing.T) {
	g := repo(t)
	commit(t, g, "a.go", 30)
	commit(t, g, "gen/b.go", 50)
	ctx := context.Background()
	if n, err := g.Size(ctx, "main", "work", nil); err != nil || n != 80 {
		t.Fatalf("size = %d, %v; want 80", n, err)
	}
	if n, _ := g.Size(ctx, "main", "work", []string{"gen/**"}); n != 30 {
		t.Fatalf("excluded size = %d; want 30", n)
	}
	commit(t, g, "a.go", 10) // rewrite: 10 added, 30 deleted... replaced content
	if n, _ := g.Size(ctx, "main", "work", []string{"gen/**"}); n != 10 {
		t.Fatalf("size after rewrite = %d; want 10", n)
	}
}

func TestWithinUsesTolerance(t *testing.T) {
	s := config.Size{Max: 200, Tolerance: 10}
	if !Within(220, s) || Within(221, s) {
		t.Fatal("limit should be 220")
	}
}

func okVerify(context.Context, string) error { return nil }

func TestSplitBalancedAtCommitBoundary(t *testing.T) {
	g := repo(t)
	commit(t, g, "a", 100)
	commit(t, g, "b", 100)
	commit(t, g, "c", 100)
	e := Entry{Branch: "work", Base: "main", Title: "T"}
	sp, err := g.SplitEntry(context.Background(), e, config.Size{Max: 200}, okVerify)
	if err != nil {
		t.Fatal(err)
	}
	if sp.First.Branch != "work-part1" || sp.Second.Branch != "work" || sp.Second.Base != "work-part1" || sp.First.Base != "main" {
		t.Fatalf("bad stack: %+v", sp)
	}
	if sp.FirstSize != 100 && sp.FirstSize != 200 {
		t.Fatalf("first size %d", sp.FirstSize)
	}
	if sp.FirstSize+sp.SecondSize != 300 {
		t.Fatalf("sizes %d+%d", sp.FirstSize, sp.SecondSize)
	}
	if n, err := g.Size(context.Background(), "main", "work-part1", nil); err != nil || n != sp.FirstSize {
		t.Fatalf("part1 branch size %d, %v", n, err)
	}
}

func TestSplitSingleCommitNeedsModel(t *testing.T) {
	g := repo(t)
	commit(t, g, "a", 300)
	_, err := g.SplitEntry(context.Background(), Entry{Branch: "work", Base: "main"}, config.Size{Max: 200}, okVerify)
	if !errors.Is(err, ErrNeedsModel) {
		t.Fatalf("err = %v", err)
	}
}

func TestSplitUnverifiableCannotSplit(t *testing.T) {
	g := repo(t)
	commit(t, g, "a", 100)
	commit(t, g, "b", 100)
	commit(t, g, "c", 100)
	calls := 0
	verify := func(_ context.Context, rev string) error {
		calls++
		if rev != "work" {
			return fmt.Errorf("tests fail")
		}
		return nil
	}
	_, err := g.SplitEntry(context.Background(), Entry{Branch: "work", Base: "main"}, config.Size{Max: 200}, verify)
	var cs ErrCannotSplit
	if !errors.As(err, &cs) || !strings.Contains(cs.Why, "tests fail") {
		t.Fatalf("err = %v", err)
	}
	if calls > maxVerified {
		t.Fatalf("verified %d times", calls)
	}
	if out, _ := g.run(context.Background(), "branch", "--list", "work-part1"); strings.TrimSpace(string(out)) != "" {
		t.Fatal("part branch created despite failure")
	}
}

func TestBaseOnOrigin(t *testing.T) {
	run := func(origin string, merged bool) Git {
		return Git{Run: func(_ context.Context, args ...string) ([]byte, error) {
			switch args[0] {
			case "symbolic-ref":
				return []byte("origin/main\n"), nil
			case "ls-remote":
				return []byte(origin), nil
			case "merge-base":
				if merged {
					return nil, nil
				}
				return nil, errors.New("not an ancestor")
			}
			return nil, nil // fetch, rev-parse
		}}
	}
	for name, c := range map[string]struct {
		origin string
		merged bool
		want   Base
	}{
		"still on origin": {"abc\trefs/heads/x\n", false, BaseExists},
		"gone and merged": {"", true, BaseMerged},
		"gone and not":    {"", false, BaseLost},
	} {
		got, def, err := run(c.origin, c.merged).Base(context.Background(), "x")
		if err != nil || got != c.want || def != "main" {
			t.Errorf("%s: got %v %q %v", name, got, def, err)
		}
	}
	if got, _, _ := run("", false).Base(context.Background(), "main"); got != BaseExists {
		t.Errorf("the default branch is always there, got %v", got)
	}
}
