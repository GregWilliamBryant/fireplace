// Package danger keeps a record of the tool calls fp denies, across projects: a
// short index line for each, linked to a detail file holding the call itself.
package danger

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

const (
	maxSummary = 200
	maxDetail  = 1 << 20
)

// Danger is one denied call. Spec, Iteration and Task are set during a spec loop.
type Danger struct {
	Project, Session, Mode, Tool string
	Rule                         policy.RuleID
	Risk                         policy.Risk
	Subject                      string // the command or path, only its first word is indexed
	Spec, Task                   string
	Iteration                    int
	Input, Message, Cwd          string
	Transcript, CallID           string
}

// Entry is one line of the index.
type Entry struct {
	ID        string        `json:"id"`
	Time      time.Time     `json:"time"`
	Project   string        `json:"project"`
	Session   string        `json:"session"`
	Mode      string        `json:"mode"`
	Tool      string        `json:"tool"`
	Risk      policy.Risk   `json:"risk"`
	Rule      policy.RuleID `json:"rule"`
	Summary   string        `json:"summary"`
	Detail    string        `json:"detail"` // relative to the store's directory
	Spec      string        `json:"spec,omitempty"`
	Iteration int           `json:"iteration,omitempty"`
	Task      string        `json:"task,omitempty"`
}

// Detail is the whole of one denied call.
type Detail struct {
	ID         string `json:"id"`
	Input      string `json:"input"`
	Message    string `json:"message"`
	Cwd        string `json:"cwd"`
	Transcript string `json:"transcript,omitempty"`
	CallID     string `json:"call_id,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// Store is a directory holding index.jsonl and the detail files.
type Store struct{ Dir string }

// Default is the store shared by every project.
func Default() (Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return Store{}, err
	}
	return Store{Dir: filepath.Join(base, "tools", "fireplace", "dangers")}, nil
}

// Check is one line of a session's checks.jsonl: a tool call fp checked,
// whatever it decided. The lines of a session are what its dangers are a rate of.
type Check struct {
	Time    time.Time `json:"time"`
	Project string    `json:"project"`
	Session string    `json:"session"`
	Mode    string    `json:"mode"`
}

// Checked counts one call. Like Record it is safe for concurrent processes.
func (s Store) Checked(c Check) error {
	c.Time = time.Now().UTC()
	line, err := json.Marshal(c)
	if err != nil {
		return err
	}
	dir, err := s.sessionDir(c.Session)
	if err != nil {
		return err
	}
	return write(filepath.Join(s.Dir, dir, "checks.jsonl"), os.O_APPEND, append(line, '\n'))
}

// sessionDir makes the session's directory and returns it, relative to the store.
func (s Store) sessionDir(session string) (string, error) {
	rel := filepath.Join("sessions", fileName(session))
	for _, dir := range []string{s.Dir, filepath.Join(s.Dir, "sessions"), filepath.Join(s.Dir, rel)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return "", err
		}
	}
	return rel, nil
}

// Record writes the detail and then the index line, so that a line never points
// at a detail that was not written. It is safe for concurrent processes: each
// line is appended with a single write.
func (s Store) Record(d Danger) error {
	now := time.Now().UTC()
	var random [6]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	id := fmt.Sprintf("%s-%x", now.Format("20060102T150405Z"), random)
	dir, err := s.sessionDir(d.Session)
	if err != nil {
		return err
	}
	rel := filepath.Join(dir, id+".json")

	detail, err := encode(Detail{
		ID: id, Input: d.Input, Message: d.Message, Cwd: d.Cwd,
		Transcript: d.Transcript, CallID: d.CallID,
	})
	if err != nil {
		return err
	}
	line, err := json.Marshal(Entry{
		ID: id, Time: now, Project: d.Project, Session: d.Session, Mode: d.Mode,
		Tool: d.Tool, Risk: d.Risk, Rule: d.Rule, Summary: summary(d), Detail: rel,
		Spec: d.Spec, Iteration: d.Iteration, Task: d.Task,
	})
	if err != nil {
		return err
	}
	if err := write(filepath.Join(s.Dir, rel), os.O_EXCL, detail); err != nil {
		return err
	}
	return write(filepath.Join(s.Dir, "index.jsonl"), os.O_APPEND, append(line, '\n'))
}

func write(path string, flag int, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|flag, 0o600)
	if err != nil {
		return err
	}
	// The mode above applies only to a new file.
	err = f.Chmod(0o600)
	if err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

// encode cuts the longer of the input and the message until the record fits.
func encode(d Detail) ([]byte, error) {
	for {
		data, err := json.Marshal(d)
		if err != nil || len(data) <= maxDetail {
			return data, err
		}
		field := &d.Input
		if len(d.Message) > len(d.Input) {
			field = &d.Message
		}
		if *field == "" {
			return nil, fmt.Errorf("danger detail exceeds %d bytes", maxDetail)
		}
		// In proportion, as escaping makes the record longer than its fields.
		keep := int(int64(len(*field)) * (maxDetail - 1024) / int64(len(data)))
		*field = strings.ToValidUTF8((*field)[:keep], "")
		d.Truncated = true
	}
}

// summary names the rule and what was run, without the input or the message.
func summary(d Danger) string {
	words := strings.Fields(d.Subject)
	// Leading assignments often carry secrets.
	for len(words) > 0 && strings.Contains(words[0], "=") {
		words = words[1:]
	}
	s := fmt.Sprintf("%s refused by %s", d.Tool, d.Rule)
	if len(words) > 0 {
		s += ": " + words[0]
	}
	if r := []rune(s); len(r) > maxSummary {
		return string(r[:maxSummary-1]) + "…"
	}
	return s
}

// fileName keeps a session id from outside fp within the sessions directory.
func fileName(session string) string {
	name := strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, session)
	if name == "" {
		return "unknown"
	}
	return name[:min(len(name), 128)]
}
