package loop

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Listed is a folder in .local/specs as fp lists it.
type Listed struct {
	Name string
	Document
	Unreadable string // why spec.md could not be read; empty if it was
}

// Complete reports whether the spec is finished. One that cannot be read is not.
func (l Listed) Complete() bool { return l.Unreadable == "" && l.State == completeState }

// InProgress reports whether the spec is being delivered.
func (l Listed) InProgress() bool { return l.Unreadable == "" && l.State == inProgressState }

// rank orders a listing: in progress, todo, any other state, unreadable and
// then complete, so that everything unfinished comes first.
func (l Listed) rank() int {
	switch {
	case l.Unreadable != "":
		return 3
	case l.InProgress():
		return 0
	case l.State == todoState:
		return 1
	case l.Complete():
		return 4
	}
	return 2
}

// List reads every folder in root/.local/specs, unfinished specs first and by
// name within a state. A folder whose spec.md cannot be read is listed with the
// reason.
func List(root string) ([]Listed, error) {
	if err := checkLocal(root); err != nil {
		return nil, err
	}
	dir := filepath.Join(root, ".local", "specs")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var specs []Listed
	for _, entry := range entries {
		// Stat follows a link to a folder kept elsewhere. A link that leads
		// nowhere is listed, so that a spec does not silently disappear.
		info, err := os.Stat(filepath.Join(dir, entry.Name()))
		if err == nil && !info.IsDir() || err != nil && entry.Type()&fs.ModeSymlink == 0 {
			continue
		}
		listed := Listed{Name: entry.Name()}
		listed.Document, err = Spec{Root: root, Name: entry.Name()}.Read()
		switch {
		case err != nil:
			listed.Unreadable = reason(err)
		case listed.State == "":
			listed.Unreadable = "spec.md gives no state on its **State:** line"
		}
		specs = append(specs, listed)
	}
	slices.SortStableFunc(specs, func(a, b Listed) int { return cmp.Compare(a.rank(), b.rank()) })
	return specs, nil
}

// reason says briefly why Read failed. The listing already names the spec, so
// the path is left out.
func reason(err error) string {
	var pathError *fs.PathError
	switch {
	case errors.Is(err, errNoState):
		return "spec.md " + errNoState.Error()
	case errors.Is(err, fs.ErrNotExist):
		return "no spec.md"
	case errors.As(err, &pathError):
		return "cannot read spec.md: " + pathError.Err.Error()
	}
	return err.Error()
}
