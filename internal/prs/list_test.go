package prs

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

type fakeLister struct {
	open []OpenPR
	err  error
}

func (f fakeLister) OpenPRs(context.Context) ([]OpenPR, error) { return f.open, f.err }

func listFixture(t *testing.T) (Store, time.Time) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	s := NewStore(t.TempDir())
	err := s.Update(func(f *File) error {
		_ = f.Queue(Entry{Branch: "a", Title: "A", Queued: now.Add(-3 * time.Hour), State: StateHeld, Reason: "held until 17:30"})
		_ = f.Queue(Entry{Branch: "b", Title: "B", Queued: now.Add(-10 * time.Minute)})
		_ = f.Queue(Entry{Branch: "c", Title: "C", Queued: now})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s, now
}

func TestListShowsQueuedAndOpenWithoutWriting(t *testing.T) {
	s, now := listFixture(t)
	before, _ := os.ReadFile(s.Path)
	l, err := List(context.Background(), s, fakeLister{open: []OpenPR{{Number: 7, Branch: "c", Title: "C", Created: now.Add(-72 * time.Hour)}}}, now)
	if err != nil || l.Unavailable != "" || len(l.Rows) != 3 {
		t.Fatalf("%+v, %v", l, err)
	}
	var out bytes.Buffer
	l.Write(&out)
	for _, want := range []string{"#7", "in review", "3d", "held until 17:30", "3h", "queued", "10m"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	if after, _ := os.ReadFile(s.Path); !bytes.Equal(before, after) {
		t.Error("listing changed the state file")
	}
}

func TestListWithoutGitHubStillShowsQueue(t *testing.T) {
	s, now := listFixture(t)
	l, err := List(context.Background(), s, fakeLister{err: errors.New("not logged in")}, now)
	if err != nil || len(l.Rows) != 3 || !strings.Contains(l.Unavailable, "not logged in") {
		t.Fatalf("%+v, %v", l, err)
	}
	var out bytes.Buffer
	l.Write(&out)
	if !strings.Contains(out.String(), "review state unavailable") {
		t.Error(out.String())
	}
}

func TestListUnusableStateIsReported(t *testing.T) {
	s := NewStore(t.TempDir())
	_ = os.MkdirAll(s.Path[:strings.LastIndex(s.Path, "/")], 0o755)
	_ = os.WriteFile(s.Path, []byte("{"), 0o644)
	if _, err := List(context.Background(), s, fakeLister{}, time.Now()); !errors.Is(err, ErrUnusable) {
		t.Fatal(err)
	}
}

func TestListShowsBaseChangeAndReflow(t *testing.T) {
	now := time.Unix(10000, 0)
	e := Entry{Branch: "b", Base: "a", Title: "T", Raised: now, Number: 2,
		Changes: []Change{{ChangePushed, now.Add(-2 * time.Hour)}}, Reflows: []Change{{"merged a", now.Add(-time.Minute)}}}
	s := Store{Path: t.TempDir() + "/prs.json"}
	if err := s.Update(func(f *File) error { f.Entries = append(f.Entries, e); return nil }); err != nil {
		t.Fatal(err)
	}
	l, err := List(context.Background(), s, fakeLister{open: []OpenPR{{Number: 2, Branch: "b", Title: "T", Created: now}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	l.Write(&b)
	for _, want := range []string{"(on a)", "change: pushed 2h ago", "reflow: merged a 1m ago"} {
		if !strings.Contains(b.String(), want) {
			t.Fatalf("missing %q in %q", want, b.String())
		}
	}
}
