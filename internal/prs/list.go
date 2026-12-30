package prs

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"time"
)

// Listing is what `fp -prs` shows: queued entries and the author's open pull
// requests. Building it changes nothing.
type Listing struct {
	Rows []Row
	// Unavailable is why review state could not be read; empty when it was.
	Unavailable string
}

// Row is one line of the listing.
type Row struct {
	Ref    string // "#12" for a pull request, the branch for a queued entry
	Title  string
	State  string
	Age    time.Duration
	Reason string
	Base   string // the branch it is stacked on
	// Change and Reflow are the last change detected and the last reflow
	// applied, each with its kind and age; empty when there is none.
	Change, Reflow string
}

// OpenPR is an open pull request of the author.
type OpenPR struct {
	Number  int
	Branch  string
	Title   string
	Created time.Time
}

// Lister reads the author's open pull requests.
type Lister interface {
	OpenPRs(ctx context.Context) ([]OpenPR, error)
}

// OpenPRs lists the current user's open pull requests with their titles.
func (g GH) OpenPRs(ctx context.Context) ([]OpenPR, error) {
	out, err := g.run(ctx, "pr", "list", "--author", "@me", "--state", "open", "--limit", "1000", "--json", "number,headRefName,title,createdAt")
	if err != nil {
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	var list []struct {
		Number  int       `json:"number"`
		Head    string    `json:"headRefName"`
		Title   string    `json:"title"`
		Created time.Time `json:"createdAt"`
	}
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("gh pr list: unreadable output: %w", err)
	}
	prs := make([]OpenPR, len(list))
	for i, p := range list {
		prs[i] = OpenPR{p.Number, p.Head, p.Title, p.Created}
	}
	return prs, nil
}

// List reads the state file and GitHub without writing either. An entry whose
// branch has an open pull request is shown as that pull request, since GitHub
// is authoritative. If GitHub cannot be read, queued entries are still listed.
func List(ctx context.Context, s Store, l Lister, now time.Time) (Listing, error) {
	f, err := s.Load()
	if err != nil {
		return Listing{}, err
	}
	var res Listing
	open, oerr := l.OpenPRs(ctx)
	if oerr != nil {
		res.Unavailable = oerr.Error()
	}
	byBranch := map[string]bool{}
	for _, p := range open {
		byBranch[p.Branch] = true
		row := Row{Ref: fmt.Sprintf("#%d", p.Number), Title: p.Title, State: StateInReview, Age: now.Sub(p.Created)}
		if i := f.Find(p.Branch); i >= 0 {
			e := f.Entries[i]
			row.Base, row.Change, row.Reflow = e.Base, lastChange(e.Changes, now), lastChange(e.Reflows, now)
			if e.State != "" {
				row.State, row.Reason = e.State, e.Reason
			}
		}
		res.Rows = append(res.Rows, row)
	}
	for _, e := range f.Pending() {
		if byBranch[e.Branch] {
			continue
		}
		state := e.State
		if state == "" {
			state = StateQueued
		}
		res.Rows = append(res.Rows, Row{Ref: e.Branch, Title: e.Title, State: state, Age: now.Sub(e.Queued), Reason: e.Reason, Base: e.Base})
	}
	// Entries that need an engineer come first: they block what is stacked on them.
	sort.SliceStable(res.Rows, func(i, j int) bool {
		return res.Rows[i].State == StateNeedsEngineer && res.Rows[j].State != StateNeedsEngineer
	})
	return res, nil
}

// Write prints the listing.
func (l Listing) Write(w io.Writer) {
	if len(l.Rows) == 0 {
		_, _ = fmt.Fprintln(w, "prs: nothing queued or in review")
	}
	for _, r := range l.Rows {
		line := fmt.Sprintf("%-18s %-16s %-5s %s", r.Ref, r.State, age(r.Age), r.Title)
		if r.Base != "" {
			line += " (on " + r.Base + ")"
		}
		if r.Change != "" {
			line += " [change: " + r.Change + "]"
		}
		if r.Reflow != "" {
			line += " [reflow: " + r.Reflow + "]"
		}
		if r.Reason != "" {
			line += " — " + r.Reason
		}
		_, _ = fmt.Fprintln(w, line)
	}
	if l.Unavailable != "" {
		_, _ = fmt.Fprintln(w, "prs: review state unavailable: "+l.Unavailable)
	}
}

func age(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", max(int(d/time.Minute), 0))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

func lastChange(cs []Change, now time.Time) string {
	if len(cs) == 0 {
		return ""
	}
	c := cs[len(cs)-1]
	return c.Kind + " " + age(now.Sub(c.At)) + " ago"
}
