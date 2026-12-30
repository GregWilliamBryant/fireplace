package event

import (
	"encoding/json"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

type Event interface{ event() }

type Tokens struct {
	Input      int
	Output     int
	CacheRead  int
	CacheWrite int
}

func (t Tokens) Context() int { return t.Input + t.CacheRead + t.CacheWrite }

type SessionStarted struct {
	ID    string
	Model string
	Cwd   string
	Tools []string
}

type StatusChanged struct{ State string }

type ContextUsed struct{ Tokens Tokens }

type Compacted struct {
	Trigger string
	Before  int
}

type TextDelta struct{ Text string }

type ThinkingDelta struct{ Text string }

type MessageEnded struct{}

type ToolCalled struct {
	ID    string
	Name  string
	Input json.RawMessage
}

type ToolReturned struct {
	ID      string
	Content string
	IsError bool
}

type Completed struct {
	Result     string
	Structured json.RawMessage
	IsError    bool
	// LimitReached is set when the session ended because a usage limit refused it.
	LimitReached bool
	// Spend is what the session reported using. Unlike Cost and Tokens, it tells
	// a value that was not reported from zero.
	Spend    usage.Spend
	Cost     float64
	Turns    int
	Duration time.Duration
	Tokens   Tokens
	Window   int
	Denied   []string
}

// RateLimit is what Claude said about the plan's usage limits after a request.
// Anything it did not report is left zero.
type RateLimit struct {
	Status     string // allowed, allowed_warning or rejected
	Limit      string // the limit Status and ResetsAt are about
	ResetsAt   time.Time
	FiveHour   usage.Window
	Weekly     usage.Window
	ExtraInUse bool // paid extra usage is serving requests
	// ExtraAllowed says paid extra usage would serve requests past a full limit.
	ExtraAllowed bool
}

type Failed struct{ Err error }

// Warning reports something that went wrong without ending the session.
type Warning struct{ Message string }

// Denied reports that fp refused a tool call.
type Denied struct {
	ID     string
	Tool   string
	Target string
	Reason string
}

func (SessionStarted) event() {}
func (StatusChanged) event()  {}
func (ContextUsed) event()    {}
func (Compacted) event()      {}
func (TextDelta) event()      {}
func (ThinkingDelta) event()  {}
func (MessageEnded) event()   {}
func (ToolCalled) event()     {}
func (ToolReturned) event()   {}
func (Completed) event()      {}
func (RateLimit) event()      {}
func (Failed) event()         {}
func (Denied) event()         {}
func (Warning) event()        {}
