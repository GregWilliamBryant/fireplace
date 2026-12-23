package loop

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Changes lists the paths with uncommitted changes, untracked files included, in
// the git working tree that holds root. fp's own files are not counted, so that a
// repository which does not ignore them can still be run.
func Changes(ctx context.Context, root string) ([]string, error) {
	cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "status", "--porcelain", "-z",
		"--untracked-files=all", "--", ":/", ":(exclude).local/tools/fireplace")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("git status: %s", strings.TrimSpace(string(exit.Stderr)))
		}
		return nil, fmt.Errorf("git status: %w", err)
	}
	var paths []string
	entries := strings.Split(string(out), "\x00")
	for i := 0; i < len(entries); i++ {
		if len(entries[i]) < 4 {
			continue
		}
		paths = append(paths, entries[i][3:])
		// A rename or copy is followed by the path it came from.
		if strings.ContainsAny(entries[i][:2], "RC") {
			i++
		}
	}
	return paths, nil
}
