package policy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxSummary bounds how much of a command or path is logged.
const maxSummary = 400

// Entry is one decision, written as a line of JSON.
type Entry struct {
	Time     time.Time `json:"time"`
	Tool     string    `json:"tool"`
	Input    string    `json:"input"`
	Allowed  bool      `json:"allowed"`
	Reason   string    `json:"reason"`
	Subagent bool      `json:"subagent,omitempty"`
}

// Log appends decisions to a file.
type Log struct {
	path string
	mu   sync.Mutex
}

// LogPath is where a repository's decisions are recorded.
func LogPath(root string) string {
	return filepath.Join(root, ".local", "tools", "fireplace", "decisions.jsonl")
}

func NewLog(path string) *Log { return &Log{path: path} }

func Summary(s string) string {
	if r := []rune(s); len(r) > maxSummary {
		return string(r[:maxSummary]) + "…"
	}
	return s
}

func (l *Log) Append(r Request, d Decision) error {
	line, err := json.Marshal(Entry{
		Time: time.Now().UTC(), Tool: r.Tool, Input: Summary(r.Subject()),
		Allowed: d.Allow, Reason: d.Reason, Subagent: r.Subagent,
	})
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}
