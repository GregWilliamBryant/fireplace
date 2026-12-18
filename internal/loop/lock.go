package loop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

var errLocked = errors.New("locked")

// ErrRunning reports a spec whose lock another run holds.
var ErrRunning = errors.New("a loop is already running")

// lock takes the spec's lock. The operating system releases it when fp exits,
// however it exits, so a lock left by a crash does not block the next run. The
// file itself stays: removing it would let two runs lock different files.
func lock(s Spec) (release func(), err error) {
	name := filepath.Join(toolDir(s.Root), "locks", s.Name+".lock")
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if errors.Is(err, errLocked) {
			return nil, fmt.Errorf("%w for %s (lock %s)", ErrRunning, s.Name, name)
		}
		return nil, fmt.Errorf("lock %s: %w", name, err)
	}
	return func() { _ = f.Close() }, nil
}
