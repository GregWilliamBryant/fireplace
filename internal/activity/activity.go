package activity

import (
	"encoding/json"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

type Kind int

const (
	Prompt Kind = iota
	Thinking
	Message
	Investigate
	Implement
	Execute
	Delegate
	Other
	Notice
	Result
	Danger   // something fp stopped
	Boundary // where a loop's iteration starts or ended
)

type Call struct {
	ID       string
	Tool     string
	Target   string
	Path     string
	Input    json.RawMessage
	Output   string
	IsError  bool
	Returned bool
}

type Outcome struct {
	Turns    int
	Tokens   event.Tokens
	Cost     float64
	Duration time.Duration
	Denied   []string
}

type Activity struct {
	ID         int
	Kind       Kind
	Text       string
	Structured json.RawMessage
	Calls      []Call
	Outcome    *Outcome
	Failed     bool
	Pinned     bool
	Open       bool
	Started    time.Time
	Updated    time.Time
	Finished   time.Time
}

// Cache is the latest model call's context by cache state: read from the cache,
// newly written to it, or uncached.
type Cache struct{ Read, Write, Uncached int }

type Session struct {
	Model   string
	State   string
	Context int
	Window  int
	// Cache splits Context by what the prompt cache did with it.
	Cache       Cache
	Cost        float64
	Turns       int
	Compactions int
}

func (a Activity) Pending() int {
	pending := 0
	for _, c := range a.Calls {
		if !c.Returned {
			pending++
		}
	}
	return pending
}

func (a Activity) Running() bool { return a.Open || a.Pending() > 0 }

func (a Activity) Failures() int {
	failures := 0
	for _, c := range a.Calls {
		if c.IsError {
			failures++
		}
	}
	return failures
}

func (a Activity) Failing() bool { return a.Failed || a.Failures() > 0 }

func (a Activity) Files() int {
	seen := map[string]bool{}
	for _, c := range a.Calls {
		if c.Path != "" {
			seen[c.Path] = true
		}
	}
	return len(seen)
}

func (a Activity) Tools() []string {
	var tools []string
	seen := map[string]bool{}
	for _, c := range a.Calls {
		if !seen[c.Tool] {
			seen[c.Tool] = true
			tools = append(tools, c.Tool)
		}
	}
	return tools
}

func (a Activity) Latest() (Call, bool) {
	if len(a.Calls) == 0 {
		return Call{}, false
	}
	return a.Calls[len(a.Calls)-1], true
}

func (a Activity) FirstError() string {
	for _, c := range a.Calls {
		if c.IsError {
			return c.Output
		}
	}
	return ""
}
