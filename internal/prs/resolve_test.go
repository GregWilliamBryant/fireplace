package prs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspacePublishResolvesConflictWithoutForce(t *testing.T) {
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
	gitIn(t, dir, "checkout", "-q", "-b", "c", "main")
	write(t, dir, "f", "c1")
	gitIn(t, dir, "push", "-q", "origin", "a", "c")
	gitIn(t, dir, "checkout", "-q", "main")
	g := Git{Dir: dir}
	ctx := context.Background()

	wt, cleanup, err := g.Workspace(ctx, "c", "a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(g.Change(ctx, "c", "a"), "fa1") {
		t.Fatalf("change = %q", g.Change(ctx, "c", "a"))
	}
	before := remoteTip(t, dir, "c")
	var c ErrConflict
	if err := g.Publish(ctx, wt, "c", "a", nil); !errors.As(err, &c) {
		t.Fatalf("unresolved publish = %v", err)
	}
	if remoteTip(t, dir, "c") != before {
		t.Fatal("origin changed while unresolved")
	}
	if err := os.WriteFile(filepath.Join(wt, "f"), []byte("both"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "f")
	if err := g.Publish(ctx, wt, "c", "a", nil); err != nil {
		t.Fatal(err)
	}
	if remoteTip(t, dir, "c") == before {
		t.Fatal("resolution not pushed")
	}
	cleanup()
	if _, err := os.Stat(wt); err == nil {
		t.Fatal("worktree left behind")
	}
}
