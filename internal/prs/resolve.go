package prs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Workspace starts the reflow merge of origin/from into origin/branch in a
// temporary detached worktree and leaves it unfinished for the agent. The
// merge conflict, if any, is left in the files. cleanup removes the worktree.
func (g Git) Workspace(ctx context.Context, branch, from string) (dir string, cleanup func(), err error) {
	if _, err := g.run(ctx, "fetch", "origin", branch, from); err != nil {
		return "", nil, err
	}
	scratch := filepath.Join(g.Dir, ".local", "tmp")
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return "", nil, err
	}
	wt, err := os.MkdirTemp(scratch, "resolve-")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() {
		_, _ = g.run(context.WithoutCancel(ctx), "worktree", "remove", "--force", wt)
		_ = os.RemoveAll(wt)
	}
	if _, err := g.run(ctx, "worktree", "add", "--detach", wt, "origin/"+branch); err != nil {
		cleanup()
		return "", nil, err
	}
	w := Git{Dir: wt, Run: g.Run}
	msg := fmt.Sprintf("Merge %s into %s", from, branch)
	// A conflict is the expected outcome here; the merge stays in progress.
	_, _ = w.run(ctx, "merge", "--no-ff", "--no-commit", "-m", msg, "origin/"+from)
	return wt, cleanup, nil
}

// Change describes what origin/from holds that origin/branch lacks: its commit
// subjects, for the agent to understand the reason for the change.
func (g Git) Change(ctx context.Context, branch, from string) string {
	out, err := g.run(ctx, "log", "--format=%h %s%n%b", "origin/"+branch+"..origin/"+from)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// Publish finishes the merge begun by Workspace in dir: it completes it when
// the agent left it staged, requires that no conflict remains and that the
// result contains origin/branch, verifies it and pushes it without force.
func (g Git) Publish(ctx context.Context, dir, branch, from string, verify Verifier) error {
	w := Git{Dir: dir, Run: g.Run}
	if _, err := w.run(ctx, "rev-parse", "-q", "--verify", "MERGE_HEAD"); err == nil {
		if _, err := w.run(ctx, "commit", "--no-edit"); err != nil {
			return ErrConflict{Why: "merge is unresolved: " + short(err)}
		}
	}
	for _, rev := range []string{"origin/" + branch, "origin/" + from} {
		if _, err := w.run(ctx, "merge-base", "--is-ancestor", rev, "HEAD"); err != nil {
			return ErrConflict{Why: fmt.Sprintf("the resolution does not contain %s", rev)}
		}
	}
	out, err := w.run(ctx, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	sha := strings.TrimSpace(string(out))
	if verify != nil {
		if err := verify(ctx, sha); err != nil {
			return ErrConflict{Why: "checks fail after resolution: " + short(err)}
		}
	}
	_, err = g.run(ctx, "push", "origin", sha+":refs/heads/"+branch)
	return err
}
