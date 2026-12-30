package loop

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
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
	Kind         Kind    `json:"kind,omitempty"`
	Verdict      Verdict `json:"verdict,omitempty"`
	Worked       string  `json:"worked,omitempty"`
	Disagreement string  `json:"disagreement,omitempty"`
	// Phase is the phase Worked was in when the iteration started.
	Phase Phase `json:"phase,omitempty"`
	// Size is the working branch's size against its base when the iteration
	// ended; Overrun is set when it was over the limit.
	Size    int  `json:"size,omitempty"`
	Overrun bool `json:"overrun,omitempty"`
	// Usage is absent from records written before usage was measured.
	Usage *usage.Measurement `json:"usage,omitempty"`
}

// Phase is the stage of a task's delivery an iteration spent on it.
type Phase string

const (
	Implementation Phase = "implementation"
	Delivery       Phase = "delivery"
)

func phaseOf(before Document, task string) Phase {
	switch {
	case task == "":
		return ""
	case before.marker(task) == markerCodeComplete:
		return Delivery
	}
	return Implementation
}

// ReadRecords is every iteration recorded in the repository, oldest first. A
// line that cannot be decoded, such as one cut short by a crash, is left out.
func ReadRecords(root string) ([]Record, error) {
	data, err := os.ReadFile(LogPath(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var records []Record
	for _, line := range bytes.Split(data, []byte("\n")) {
		var r Record
		if json.Unmarshal(line, &r) == nil && r.Spec != "" {
			records = append(records, r)
		}
	}
	return records, nil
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
