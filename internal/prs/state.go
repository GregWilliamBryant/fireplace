// Package prs holds the queue of pull requests waiting to be raised and the
// state file that persists it.
package prs

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Version is the state file format this build reads and writes.
const Version = 1

// ErrUnusable reports a state file that cannot be read or has an unknown
// version. The file is left untouched and the error names its path.
var ErrUnusable = errors.New("prs state unusable")

// Entry is a pull request waiting to be raised, or one already raised.
type Entry struct {
	Branch string    `json:"branch"`
	Base   string    `json:"base"`
	Title  string    `json:"title"`
	Body   string    `json:"body"`
	Spec   string    `json:"spec"`
	Queued time.Time `json:"queued"`
	// Reason is why the entry is still waiting; empty once raised.
	Reason string `json:"reason,omitempty"`
	// State is one of the State constants while the entry waits; empty means
	// not yet evaluated.
	State string `json:"state,omitempty"`
	// Split marks an entry produced by splitting; it is never split again.
	Split bool `json:"split,omitempty"`
	// Failures counts consecutive failed attempts to raise the entry.
	Failures int `json:"failures,omitempty"`
	// Raised is when fp raised the pull request, zero while queued.
	Raised time.Time `json:"raised,omitzero"`
	Number int       `json:"number,omitempty"`
	// Seen is what GitHub last showed of the raised pull request.
	Seen Seen `json:"seen,omitzero"`
	// Changes are the changes detected since it was raised, oldest first.
	Changes []Change `json:"changes,omitempty"`
	// Reflows are the merges fp made into the branch, oldest first.
	Reflows []Change `json:"reflows,omitempty"`
	// Resolves counts agent attempts at the current reflow conflict.
	Resolves int `json:"resolves,omitempty"`
	// Answered records that an engineer answered a hold on a large rework, so
	// the next reflow proceeds; it clears once the merge is made.
	Answered bool `json:"answered,omitempty"`
}

// Seen is the observable state of a pull request, compared between evaluations.
type Seen struct {
	Head     string `json:"head,omitempty"`
	Comments int    `json:"comments,omitempty"`
	Reviews  int    `json:"reviews,omitempty"`
	Closed   bool   `json:"closed,omitempty"`
	Merged   bool   `json:"merged,omitempty"`
	// BaseMerged is set once the base branch was merged.
	BaseMerged bool `json:"base_merged,omitempty"`
	Changes    bool `json:"changes,omitempty"`
}

// The kinds of change detected on a raised pull request.
const (
	ChangePushed    = "pushed"
	ChangeMerged    = "base-merged"
	ChangeClosed    = "closed"
	ChangeRequested = "changes-requested"
	ChangeComment   = "comment"
)

// Change is one detected change and when it was detected.
type Change struct {
	Kind string    `json:"kind"`
	At   time.Time `json:"at"`
}

// File is the content of the state file.
type File struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries"`
	// Evaluated is when the queue was last evaluated, zero if never.
	Evaluated time.Time `json:"evaluated,omitzero"`
}

// Find returns the index of the entry for branch, or -1.
func (f *File) Find(branch string) int {
	for i, e := range f.Entries {
		if e.Branch == branch {
			return i
		}
	}
	return -1
}

// Queue adds e, replacing an unraised entry for the same branch. A raised
// branch is immutable.
func (f *File) Queue(e Entry) error {
	i := f.Find(e.Branch)
	switch {
	case i < 0:
		f.Entries = append(f.Entries, e)
	case !f.Entries[i].Raised.IsZero():
		return fmt.Errorf("branch %s was already raised; queue later work on a new branch", e.Branch)
	default:
		e.Queued = f.Entries[i].Queued
		f.Entries[i] = e
	}
	return nil
}

// Pending returns the unraised entries, oldest first.
func (f *File) Pending() []Entry {
	var out []Entry
	for _, e := range f.Entries {
		if e.Raised.IsZero() {
			out = append(out, e)
		}
	}
	return out
}

// Active reports whether the queue holds an entry to raise or a raised pull
// request still to monitor.
func (f *File) Active() bool {
	for _, e := range f.Entries {
		if e.Raised.IsZero() || !e.Seen.Closed && !e.Seen.Merged {
			return true
		}
	}
	return false
}

// Remote is what GitHub reports for a branch's pull request.
type Remote struct {
	Number int
	Open   bool
	Merged bool
	Seen   Seen
}

// Reconcile makes GitHub authoritative: an entry whose branch has an open or
// merged pull request is recorded as raised (keeping the first raise time),
// never raised again. It reports whether anything changed.
func (f *File) Reconcile(remote map[string]Remote, now time.Time) bool {
	changed := false
	for i := range f.Entries {
		e := &f.Entries[i]
		r, ok := remote[e.Branch]
		if ok && !e.Raised.IsZero() {
			changed = e.observe(r, remote[e.Base].Merged, now) || changed
		}
		if !ok || (!r.Open && !r.Merged) {
			continue
		}
		keep := e.State == StateConflict && !e.Raised.IsZero()
		if e.Raised.IsZero() || e.Number != r.Number || !keep && (e.Reason != "" || e.State != "") {
			if e.Raised.IsZero() {
				e.Raised = now
			}
			e.Number = r.Number
			if !keep {
				e.Reason, e.State = "", ""
			}
			changed = true
		}
	}
	return f.retarget(remote) || changed
}

// observe records the changes between what was last seen of e's pull request
// and r, in a fixed order, and remembers r. The first sight records nothing.
func (e *Entry) observe(r Remote, baseMerged bool, now time.Time) bool {
	was, is := e.Seen, r.Seen
	is.Closed, is.Merged, is.BaseMerged = !r.Open && !r.Merged, r.Merged, baseMerged || was.BaseMerged
	if is == was {
		return false
	}
	if was != (Seen{}) {
		for _, c := range []struct {
			kind string
			on   bool
		}{
			{ChangePushed, is.Head != was.Head},
			{ChangeMerged, is.BaseMerged && !was.BaseMerged},
			{ChangeClosed, is.Closed && !was.Closed},
			{ChangeRequested, is.Changes && !was.Changes},
			{ChangeComment, is.Comments > was.Comments || is.Reviews > was.Reviews},
		} {
			if c.on {
				e.Changes = append(e.Changes, Change{c.kind, now})
			}
		}
	}
	e.Seen = is
	return true
}

// retarget moves each unraised entry whose base branch has been merged onto the
// base that branch was merged into. GitHub deletes a merged branch, and a pull
// request cannot be created against a branch that no longer exists.
func (f *File) retarget(remote map[string]Remote) bool {
	changed := false
	for i := range f.Entries {
		e := &f.Entries[i]
		if !e.Raised.IsZero() {
			continue
		}
		// The bound stops a cycle in a hand-edited file.
		for range len(f.Entries) {
			j := f.Find(e.Base)
			if j < 0 || !remote[e.Base].Merged {
				break
			}
			e.Base = f.Entries[j].Base
			changed = true
		}
	}
	return changed
}

// Retry lets entries that gave up after repeated failures be tried again.
func (f *File) Retry() {
	for i := range f.Entries {
		if e := &f.Entries[i]; e.Raised.IsZero() && e.Failures > 0 && e.State == StateNeedsEngineer {
			e.Failures, e.State = 0, StateQueued
		}
		// An engineer's answer resumes a stopped reflow from where it stopped.
		if e := &f.Entries[i]; !e.Raised.IsZero() && e.State == StateNeedsEngineer {
			e.State, e.Reason, e.Resolves, e.Answered = "", "", 0, true
		}
	}
}

// Store is the state file at Path.
type Store struct{ Path string }

// NewStore places the state file under the repository's tool directory.
func NewStore(root string) Store {
	return Store{Path: filepath.Join(root, ".local", "tools", "fireplace", "prs.json")}
}

// Load reads the file; a missing file is an empty queue.
func (s Store) Load() (File, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, os.ErrNotExist) {
		return File{Version: Version}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("%w: %s: %v", ErrUnusable, s.Path, err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("%w: %s: %v", ErrUnusable, s.Path, err)
	}
	if f.Version != Version {
		return File{}, fmt.Errorf("%w: %s: version %d, want %d", ErrUnusable, s.Path, f.Version, Version)
	}
	return f, nil
}

// Update runs fn on the current state while holding the state lock, so
// concurrent fp processes serialise: whatever fn does, such as raising an
// entry, happens once. The file is rewritten atomically when fn returns nil
// and left untouched when it returns an error or the file is unusable.
func (s Store) Update(fn func(*File) error) error {
	release, err := s.lock()
	if err != nil {
		return err
	}
	defer release()
	f, err := s.Load()
	if err != nil {
		return err
	}
	if err := fn(&f); err != nil {
		return err
	}
	return s.save(f)
}

func (s Store) save(f File) error {
	f.Version = Version
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.Path), "prs-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path)
}

var errLocked = errors.New("locked")

const lockWait = 30 * time.Second

func (s Store) lock() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o755); err != nil {
		return nil, err
	}
	name := s.Path + ".lock"
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		err := lockFile(f)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if !errors.Is(err, errLocked) || time.Now().After(deadline) {
			_ = f.Close()
			return nil, fmt.Errorf("lock %s: %w", name, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
