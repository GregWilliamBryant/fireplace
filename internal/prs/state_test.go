package prs

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func entry(branch string) Entry {
	return Entry{Branch: branch, Base: "main", Title: "t", Spec: "s", Queued: time.Unix(100, 0).UTC(), Reason: "held"}
}

func TestMissingFileIsEmptyQueue(t *testing.T) {
	f, err := NewStore(t.TempDir()).Load()
	if err != nil || len(f.Entries) != 0 || f.Version != Version {
		t.Fatalf("got %+v, %v", f, err)
	}
}

func TestQueueRoundTripAndReplace(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := s.Update(func(f *File) error { return f.Queue(entry("a")) }); err != nil {
		t.Fatal(err)
	}
	later := entry("a")
	later.Title, later.Queued = "new", time.Unix(900, 0).UTC()
	if err := s.Update(func(f *File) error { return f.Queue(later) }); err != nil {
		t.Fatal(err)
	}
	f, _ := s.Load()
	if len(f.Entries) != 1 || f.Entries[0].Title != "new" || !f.Entries[0].Queued.Equal(time.Unix(100, 0)) {
		t.Fatalf("got %+v", f.Entries)
	}
}

func TestRaisedBranchIsImmutable(t *testing.T) {
	var f File
	e := entry("a")
	e.Raised = time.Unix(5, 0)
	f.Entries = []Entry{e}
	if err := f.Queue(entry("a")); err == nil {
		t.Fatal("expected error")
	}
}

func TestUnusableFileUntouched(t *testing.T) {
	for name, content := range map[string]string{"garbage": "{nope", "version": `{"version":99,"entries":[]}`} {
		t.Run(name, func(t *testing.T) {
			s := NewStore(t.TempDir())
			_ = os.MkdirAll(filepath.Dir(s.Path), 0o755)
			_ = os.WriteFile(s.Path, []byte(content), 0o644)
			ran := false
			err := s.Update(func(*File) error { ran = true; return nil })
			if !errors.Is(err, ErrUnusable) || ran {
				t.Fatalf("err=%v ran=%v", err, ran)
			}
			if got, _ := os.ReadFile(s.Path); string(got) != content {
				t.Fatalf("file changed: %s", got)
			}
		})
	}
}

func TestFailedUpdateLeavesFile(t *testing.T) {
	s := NewStore(t.TempDir())
	_ = s.Update(func(f *File) error { return f.Queue(entry("a")) })
	_ = s.Update(func(f *File) error { f.Entries = nil; return errors.New("boom") })
	if f, _ := s.Load(); len(f.Entries) != 1 {
		t.Fatalf("got %+v", f)
	}
}

func TestReconcileGitHubAuthoritative(t *testing.T) {
	var f File
	f.Entries = []Entry{entry("open"), entry("merged"), entry("none"), entry("closed")}
	now := time.Unix(500, 0)
	changed := f.Reconcile(map[string]Remote{
		"open": {Number: 7, Open: true}, "merged": {Number: 8, Merged: true}, "closed": {Number: 9},
	}, now)
	if !changed || len(f.Pending()) != 2 {
		t.Fatalf("changed=%v pending=%+v", changed, f.Pending())
	}
	if f.Entries[0].Number != 7 || f.Entries[0].Reason != "" || f.Entries[1].Number != 8 {
		t.Fatalf("got %+v", f.Entries)
	}
	if f.Reconcile(map[string]Remote{"open": {Number: 7, Open: true}}, now.Add(time.Hour)) {
		t.Fatal("second reconcile should change nothing")
	}
}

func TestConcurrentEvaluatorsRaiseOnce(t *testing.T) {
	s := NewStore(t.TempDir())
	_ = s.Update(func(f *File) error { return f.Queue(entry("a")) })
	var mu sync.Mutex
	raises := 0
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.Update(func(f *File) error {
				i := f.Find("a")
				if !f.Entries[i].Raised.IsZero() {
					return nil
				}
				mu.Lock()
				raises++
				mu.Unlock()
				f.Entries[i].Raised = time.Now()
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if raises != 1 {
		t.Fatalf("raised %d times", raises)
	}
}

func TestObserveRecordsChanges(t *testing.T) {
	var f File
	e := entry("a")
	e.Raised, e.Number = time.Unix(1, 0), 5
	f.Entries = []Entry{e, {Branch: "base", Raised: time.Unix(1, 0), Number: 4}}
	f.Entries[0].Base = "base"
	at := func(n int64) time.Time { return time.Unix(n, 0) }
	rem := func(s Seen, baseMerged bool) map[string]Remote {
		return map[string]Remote{"a": {Number: 5, Open: !s.Closed, Seen: s}, "base": {Number: 4, Merged: baseMerged}}
	}
	f.Reconcile(rem(Seen{Head: "1"}, false), at(10))
	if len(f.Entries[0].Changes) != 0 {
		t.Fatalf("first sight recorded %+v", f.Entries[0].Changes)
	}
	if f.Reconcile(rem(Seen{Head: "1"}, false), at(11)) {
		t.Fatal("nothing changed")
	}
	f.Reconcile(rem(Seen{Head: "2", Comments: 1, Changes: true}, true), at(20))
	f.Reconcile(rem(Seen{Head: "2", Comments: 1, Changes: true, Closed: true}, true), at(30))
	var got []string
	for _, c := range f.Entries[0].Changes {
		got = append(got, c.Kind+"@"+strconv.FormatInt(c.At.Unix(), 10))
	}
	want := "pushed@20 base-merged@20 changes-requested@20 comment@20 closed@30"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %v", got)
	}
}
