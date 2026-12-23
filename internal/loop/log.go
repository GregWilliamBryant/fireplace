package loop

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Record is one iteration, written to the log as a line of JSON.
type Record struct {
	Spec      string    `json:"spec"`
	Iteration int       `json:"iteration"`
	Started   time.Time `json:"started"`
	Ended     time.Time `json:"ended"`
	Outcome   Outcome   `json:"outcome"`
	Task      string    `json:"task,omitempty"`
	Markers   []Marker  `json:"markers,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	Error     string    `json:"error,omitempty"`
	State     string    `json:"state"` // the spec's state afterwards
	// Worked is the task the iteration counts against, decided by spec.md;
	// Task is what the report named.
	Worked       string `json:"worked,omitempty"`
	Disagreement string `json:"disagreement,omitempty"`
}

// The policy stops an agent writing here, so it cannot rewrite the log or
// remove a lock.
func toolDir(root string) string { return filepath.Join(root, ".local", "tools", "fireplace") }

// LogPath is where a repository's iterations are recorded.
func LogPath(root string) string { return filepath.Join(toolDir(root), "loop.jsonl") }

func appendRecord(root string, r Record) error {
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(toolDir(root), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(LogPath(root), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}
