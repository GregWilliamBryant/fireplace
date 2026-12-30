package prs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

var nowFunc = time.Now

var unsafeName = regexp.MustCompile(`[^a-z0-9-]+`)

// Advance starts the next branch when the checked-out one is queued, so that
// later work is measured and queued on its own. It creates the branch from the
// furthest point of unmerged work (the default branch when the queue holds
// none), named pr/NN-<spec>, and returns its name; it returns "" when the
// checked-out branch is not queued. Uncommitted changes come with the switch.
func (g Git) Advance(ctx context.Context, store Store, size config.Size, spec string) (string, error) {
	w, err := g.Working(ctx, store, size)
	if err != nil || !w.Queued {
		// A branch that cannot be measured is left alone, as the loop treats it.
		return "", nil
	}
	f, err := store.Load()
	if err != nil {
		return "", err
	}
	from, err := g.startPoint(ctx, f)
	if err != nil {
		return "", err
	}
	slug := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(spec), "-"), "-")
	if slug == "" {
		slug = "work"
	}
	for n := len(f.Entries) + 1; n < len(f.Entries)+100; n++ {
		name := fmt.Sprintf("pr/%02d-%s", n, slug)
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+name); err == nil {
			continue
		}
		if _, err := g.run(ctx, "switch", "--quiet", "-c", name, from); err != nil {
			return "", err
		}
		return name, nil
	}
	return "", errors.New("no free branch name")
}

// Cut is one unit of a branch to be split: its title and the last commit in it.
// The last unit's Through is ignored; it ends at the branch tip.
type Cut struct {
	Title, Through string
}

// SplitAt splits e into the units named by cuts, which a review chose, each a
// pull request of its own. Cuts must name commits of the branch in order. Every
// unit must be non-empty, within the size limit, and pass verify. Nothing is
// pushed and no history is rewritten: every unit but the last gets a new branch
// <branch>-partN at its last commit, and the last keeps the original branch.
func (g Git) SplitAt(ctx context.Context, e Entry, cuts []Cut, size config.Size, verify Verifier, maxParts int) ([]Entry, error) {
	if len(cuts) < 2 || len(cuts) > maxParts {
		return nil, ErrCannotSplit{Why: fmt.Sprintf("%d units proposed; between 2 and %d are allowed", len(cuts), maxParts)}
	}
	out, err := g.run(ctx, "rev-list", "--reverse", e.Base+".."+e.Branch)
	if err != nil {
		return nil, err
	}
	commits := strings.Fields(string(out))
	var ends []string // the last commit of each unit
	prev := -1
	for i, c := range cuts[:len(cuts)-1] {
		full, err := g.run(ctx, "rev-parse", "--verify", "--quiet", c.Through+"^{commit}")
		if err != nil {
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d ends at %q, which is not a commit", i+1, c.Through)}
		}
		sha := strings.TrimSpace(string(full))
		at := slices.Index(commits, sha)
		switch {
		case at < 0:
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d ends at %s, which is not on branch %s", i+1, c.Through, e.Branch)}
		case at <= prev:
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d ends at %s, which is not after the unit before it", i+1, c.Through)}
		case at == len(commits)-1:
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d ends at the branch tip, leaving nothing for the units after it", i+1)}
		}
		prev = at
		ends = append(ends, sha)
	}
	ends = append(ends, e.Branch)
	from := e.Base
	for i, rev := range ends {
		n, err := g.Size(ctx, from, rev, size.Exclude)
		if err != nil {
			return nil, err
		}
		switch {
		case n == 0:
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d changes nothing outside the excluded paths", i+1)}
		case n > size.Limit():
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d is %d lines; the limit is %d", i+1, n, size.Limit())}
		}
		from = rev
	}
	for i, rev := range ends {
		if err := verify(ctx, rev); err != nil {
			return nil, ErrCannotSplit{Why: fmt.Sprintf("unit %d does not pass make lint build test: %v", i+1, err)}
		}
	}
	entries := make([]Entry, len(cuts))
	base := e.Base
	for i, c := range cuts {
		entry := e
		entry.Base, entry.Title, entry.Split = base, c.Title, true
		if i < len(cuts)-1 {
			entry.Branch = fmt.Sprintf("%s-part%d", e.Branch, i+1)
			if _, err := g.run(ctx, "branch", "--force", entry.Branch, ends[i]); err != nil {
				return nil, err
			}
		}
		entries[i], base = entry, entry.Branch
	}
	return entries, nil
}

// Submission is a branch a review judged ready, to be queued whole or as the
// units it named.
type Submission struct {
	Spec, Title, Body string
	Parts             []Cut
}

// Submit queues the checked-out branch: as one pull request, or, when the
// submission names units, as those units in order. It refuses a branch that is
// already queued or protected.
func (g Git) Submit(ctx context.Context, store Store, size config.Size, verify Verifier, maxParts int, protected []string, s Submission) error {
	w, err := g.Working(ctx, store, size)
	if err != nil {
		return err
	}
	switch {
	case w.Queued:
		return fmt.Errorf("branch %s is already queued", w.Branch)
	case w.Branch == "HEAD", slices.Contains(protected, w.Branch), w.Branch == w.Base:
		return fmt.Errorf("branch %s cannot be queued; work from a feature branch", w.Branch)
	}
	name, err := g.rename(ctx, w.Branch, s.Title)
	if err != nil {
		return err
	}
	e := Entry{Branch: name, Base: w.Base, Title: s.Title, Body: s.Body, Spec: s.Spec, State: StateQueued, Reason: "not yet evaluated"}
	entries := []Entry{e}
	if len(s.Parts) > 0 {
		if entries, err = g.SplitAt(ctx, e, s.Parts, size, verify, maxParts); err != nil {
			return err
		}
	}
	return store.Update(func(f *File) error {
		for _, e := range entries {
			e.Queued = nowFunc()
			if err := f.Queue(e); err != nil {
				return err
			}
		}
		return nil
	})
}

// rename gives an unpushed branch a name derived from its pull request title,
// made unique among local and origin branches, and returns the name in use. A
// branch already on origin, or a title with no usable words, keeps its name.
func (g Git) rename(ctx context.Context, branch, title string) (string, error) {
	slug := strings.Trim(unsafeName.ReplaceAllString(strings.ToLower(title), "-"), "-")
	if len(slug) > 50 {
		slug = strings.Trim(slug[:50], "-")
	}
	if slug == "" || g.exists(ctx, "refs/remotes/origin/"+branch) {
		return branch, nil
	}
	name := slug
	for n := 2; name != branch && (g.exists(ctx, "refs/heads/"+name) || g.exists(ctx, "refs/remotes/origin/"+name)); n++ {
		name = fmt.Sprintf("%s-%d", slug, n)
	}
	if name == branch {
		return branch, nil
	}
	if _, err := g.run(ctx, "branch", "-m", branch, name); err != nil {
		return "", err
	}
	return name, nil
}

func (g Git) exists(ctx context.Context, ref string) bool {
	_, err := g.run(ctx, "rev-parse", "--verify", "--quiet", ref)
	return err == nil
}

// Snapshot is the checked-out commit and the working tree's state, for telling
// whether anything changed between two moments.
func (g Git) Snapshot(ctx context.Context) string {
	head, _ := g.run(ctx, "rev-parse", "HEAD")
	status, _ := g.run(ctx, "status", "--porcelain")
	return strings.TrimSpace(string(head)) + "\n" + string(status)
}

// startPoint is where new work begins: the furthest queued branch that exists,
// else the default branch.
func (g Git) startPoint(ctx context.Context, f File) (string, error) {
	if b, ok := f.Furthest(nil); ok {
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			return b, nil
		}
	}
	// Work on the default branch starts from its latest state on origin; a
	// failed fetch (offline, no remote) falls back to what is already known.
	_, _ = g.run(ctx, "fetch", "--quiet", "origin")
	name, err := g.defaultBranch(ctx)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(name, "origin/") {
		if _, err := g.run(ctx, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+name); err == nil {
			return "origin/" + name, nil
		}
	}
	return name, nil
}
