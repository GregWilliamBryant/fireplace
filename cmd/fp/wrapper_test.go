package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
	"github.com/GregWilliamBryant/fireplace/internal/prs"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestWrapperQueuesTheBranchThenStartsTheNextOne(t *testing.T) {
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "root")
	gitIn(t, dir, "switch", "-q", "-c", "feature")
	spec := filepath.Join(dir, ".local", "specs", "demo")
	if err := os.MkdirAll(spec, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(spec, "spec.md"), []byte("# S\n\n**State:** In progress\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte(strings.Repeat("x\n", 120)), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", "a.txt")
	gitIn(t, dir, "commit", "-q", "-m", "a")

	cfg := config.Default("claude")
	var out bytes.Buffer
	w := wrapper(&out, dir, cfg, loop.Spec{Name: "demo", Root: dir})
	if w == nil {
		t.Fatal("the wrapper is disabled by default")
	}
	ctx := context.Background()
	before := w.Fingerprint(ctx)
	if name, err := w.Advance(ctx); err != nil || name != "" {
		t.Fatalf("advanced before queueing: %q, %v", name, err)
	}
	if err := w.Deliver(ctx, loop.Handoff{Spec: "demo", Verdict: loop.VerdictOK, Title: "Add a", Summary: "adds a"}); err != nil {
		t.Fatal(err)
	}
	f, err := prs.NewStore(dir).Load()
	if err != nil || len(f.Entries) != 1 || f.Entries[0].Branch != "demo-add-a" || f.Entries[0].Title != "demo: Add a" ||
		!strings.Contains(f.Entries[0].Body, "adds a") || f.Entries[0].Base != "main" {
		t.Fatalf("%+v, %v", f, err)
	}
	if w.Fingerprint(ctx) == before {
		t.Error("queueing did not change the fingerprint")
	}
	name, err := w.Advance(ctx)
	if err != nil || name != "pr/02-demo" || gitIn(t, dir, "branch", "--show-current") != name {
		t.Fatalf("%q, %v", name, err)
	}
	if b := branchSize(dir, cfg)(ctx); b == nil || b.Size != 0 || b.Queued || b.Base != "demo-add-a" {
		t.Errorf("after advancing: %+v", b)
	}
	cfg.PRs.Review.Enabled = false
	if wrapper(&out, dir, cfg, loop.Spec{Name: "demo", Root: dir}) != nil {
		t.Error("a disabled review still wrapped")
	}
}
