package event

import (
	"encoding/json"
	"time"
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
	Cost       float64
	Turns      int
	Duration   time.Duration
	Tokens     Tokens
	Window     int
	Denied     []string
}

type Failed struct{ Err error }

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
func (Failed) event()         {}
func (Denied) event()         {}
