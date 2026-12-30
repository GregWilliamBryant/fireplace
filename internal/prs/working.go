package prs

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

// Working is the checked-out branch measured against its base.
type Working struct {
	Branch string
	Base   string
	Size   int
	// Queued is set when Branch is itself in the queue, raised or not. Its size
	// is then measured against the entry below it.
	Queued bool
}

// Working measures the checked-out branch against its base: the nearest queued
// branch it descends from, else the repository's default branch.
func (g Git) Working(ctx context.Context, store Store, size config.Size) (Working, error) {
	out, err := g.run(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return Working{}, err
	}
	w := Working{Branch: strings.TrimSpace(string(out))}
	f, err := store.Load()
	if err != nil {
		return Working{}, err
	}
	best := -1
	for _, e := range f.Entries {
		if e.Branch == w.Branch {
			w.Queued = true
			continue
		}
		if _, err := g.run(ctx, "merge-base", "--is-ancestor", e.Branch, "HEAD"); err != nil {
			continue // not an ancestor, or no such branch
		}
		n, err := g.behind(ctx, e.Branch)
		if err == nil && (best < 0 || n < best) {
			best, w.Base = n, e.Branch
		}
	}
	if w.Base == "" {
		if w.Base, err = g.defaultBranch(ctx); err != nil {
			return Working{}, err
		}
	}
	w.Size, err = g.Size(ctx, w.Base, "HEAD", size.Exclude)
	return w, err
}

// behind counts the commits HEAD has beyond branch.
func (g Git) behind(ctx context.Context, branch string) (int, error) {
	out, err := g.run(ctx, "rev-list", "--count", branch+"..HEAD")
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(out)))
}

func (g Git) defaultBranch(ctx context.Context) (string, error) {
	if out, err := g.run(ctx, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimSpace(string(out)), nil
	}
	for _, name := range []string{"main", "master"} {
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", name); err == nil {
			return name, nil
		}
	}
	return "", fmt.Errorf("cannot tell the default branch")
}
