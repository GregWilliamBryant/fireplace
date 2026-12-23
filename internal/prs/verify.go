package prs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// MakeVerifier checks `make lint build test` at a revision in a temporary
// detached worktree under the repository's .local directory, leaving the
// working tree and branches alone.
func MakeVerifier(dir string) Verifier {
	return func(ctx context.Context, rev string) error {
		scratch := filepath.Join(dir, ".local", "tmp")
		if err := os.MkdirAll(scratch, 0o755); err != nil {
			return err
		}
		wt, err := os.MkdirTemp(scratch, "verify-")
		if err != nil {
			return err
		}
		g := Git{Dir: dir}
		if _, err := g.run(ctx, "worktree", "add", "--detach", wt, rev); err != nil {
			_ = os.RemoveAll(wt)
			return err
		}
		defer func() {
			_, _ = g.run(context.WithoutCancel(ctx), "worktree", "remove", "--force", wt)
			_ = os.RemoveAll(wt)
		}()
		cmd := exec.CommandContext(ctx, "make", "lint", "build", "test")
		cmd.Dir = wt
		if out, err := cmd.CombinedOutput(); err != nil {
			tail := strings.TrimSpace(string(out))
			if len(tail) > 400 {
				tail = "..." + tail[len(tail)-400:]
			}
			return fmt.Errorf("make lint build test at %s: %w: %s", rev, err, tail)
		}
		return nil
	}
}
