// Package transcript divides a Claude session transcript into the ordered
// parts of its context, with estimated sizes. Only a part's label and size are
// kept: the transcript's text is never retained.
package transcript

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Part is one part of the context. Tokens is an estimate.
type Part struct {
	Label  string
	Tokens int
}

// Context is the parts of a session's context at its last model call, and
// that call's exact usage.
type Context struct {
	Parts                 []Part
	Read, Write, Uncached int64 // exact, as reported for the last call
}

// Path is where Claude keeps the transcript of session id run in cwd.
func Path(home, cwd, id string) string {
	dir := strings.NewReplacer("/", "-", ".", "-").Replace(cwd)
	return filepath.Join(home, ".claude", "projects", dir, id+".jsonl")
}

// Open reads the transcript of session id run in cwd.
func Open(cwd, id string) (Context, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Context{}, err
	}
	f, err := os.Open(Path(home, cwd, id))
	if err != nil {
		return Context{}, err
	}
	defer func() { _ = f.Close() }()
	return Read(f)
}

type line struct {
	Type       string `json:"type"`
	Attachment *struct {
		Type string `json:"type"`
	} `json:"attachment"`
	Message *struct {
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input  int64 `json:"input_tokens"`
			Read   int64 `json:"cache_read_input_tokens"`
			Create int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// Read divides a transcript into parts. Their sizes are estimated as a quarter
// of their bytes, scaled so that they sum to the last call's context. It fails
// if no call reported usage.
func Read(r io.Reader) (Context, error) {
	var c Context
	var raw []int
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		label, size := "", len(sc.Bytes())
		switch {
		case l.Type == "attachment" && l.Attachment != nil:
			label = l.Attachment.Type
		case (l.Type == "user" || l.Type == "assistant") && l.Message != nil:
			label = l.Type
			size = len(l.Message.Content)
			if u := l.Message.Usage; u != nil && l.Type == "assistant" {
				c.Read, c.Write, c.Uncached = u.Read, u.Create, u.Input
			}
		}
		if label != "" {
			c.Parts = append(c.Parts, Part{Label: label})
			raw = append(raw, size)
		}
	}
	if err := sc.Err(); err != nil {
		return Context{}, err
	}
	total, sum := c.Read+c.Write+c.Uncached, 0
	if total == 0 {
		return Context{}, io.ErrUnexpectedEOF
	}
	for _, n := range raw {
		sum += n
	}
	for i := range c.Parts {
		c.Parts[i].Tokens = int(float64(raw[i]) / float64(max(sum, 1)) * float64(total))
	}
	return c, nil
}
