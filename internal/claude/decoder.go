package claude

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

const structuredOutputTool = "StructuredOutput"

type decoder struct {
	hidden map[string]bool
	calls  map[string]wireBlock // tool calls awaiting their results
}

func newDecoder() *decoder { return &decoder{hidden: map[string]bool{}, calls: map[string]wireBlock{}} }

func (d *decoder) decode(line []byte) []event.Event {
	var w wire
	if json.Unmarshal(line, &w) != nil {
		return nil
	}
	switch w.Type {
	case "system":
		return system(w)
	case "stream_event":
		return streamed(w.Event)
	case "assistant":
		return d.toolCalls(w.Message)
	case "user":
		return d.toolReturns(w.Message)
	case "rate_limit_event":
		return rateLimit(w.RateLimitInfo)
	case "result":
		return completed(w, line)
	}
	return nil
}

func system(w wire) []event.Event {
	switch w.Subtype {
	case "init":
		return []event.Event{event.SessionStarted{ID: w.SessionID, Model: w.Model, Cwd: w.Cwd, Tools: w.Tools}}
	case "status":
		return []event.Event{event.StatusChanged{State: w.Status}}
	case "compact_boundary":
		return []event.Event{event.Compacted{Trigger: w.CompactMetadata.Trigger, Before: w.CompactMetadata.PreTokens}}
	}
	return nil
}

func streamed(s *wireStream) []event.Event {
	if s == nil {
		return nil
	}
	switch s.Type {
	case "message_start":
		if s.Message == nil {
			return nil
		}
		return []event.Event{event.ContextUsed{Tokens: tokens(s.Message.Usage)}}
	case "content_block_delta":
		return delta(s)
	case "message_stop":
		return []event.Event{event.MessageEnded{}}
	}
	return nil
}

func delta(s *wireStream) []event.Event {
	switch s.Delta.Type {
	case "text_delta":
		return []event.Event{event.TextDelta{Text: s.Delta.Text}}
	case "thinking_delta":
		return []event.Event{event.ThinkingDelta{Text: s.Delta.Thinking}}
	}
	return nil
}

func (d *decoder) toolCalls(m *wireMessage) []event.Event {
	var events []event.Event
	for _, b := range blocks(m) {
		if b.Type != "tool_use" {
			continue
		}
		if b.Name == structuredOutputTool {
			d.hidden[b.ID] = true
			continue
		}
		d.calls[b.ID] = b
		events = append(events, event.ToolCalled{ID: b.ID, Name: b.Name, Input: b.Input})
	}
	return events
}

func (d *decoder) toolReturns(m *wireMessage) []event.Event {
	var events []event.Event
	for _, b := range blocks(m) {
		if b.Type != "tool_result" || d.hidden[b.ToolUseID] {
			continue
		}
		content := text(b.Content)
		events = append(events, event.ToolReturned{ID: b.ToolUseID, Content: content, IsError: b.IsError})
		call, known := d.calls[b.ToolUseID]
		delete(d.calls, b.ToolUseID)
		if reason, ok := hookRefusal(content); known && b.IsError && ok {
			r, _ := request(call.Name, call.Input, "", false)
			events = append(events, event.Denied{ID: b.ToolUseID, Tool: call.Name, Target: policy.Summary(r.Subject()), Reason: reason})
		}
	}
	return events
}

// refused records that a denial of this call has already been reported.
func (d *decoder) refused(id string) { delete(d.calls, id) }

// hookRefusal recognises the baseline hook's denial in a tool result. Claude may
// put its own words before it, but only on the same line, which keeps output
// that merely quotes the marker from being taken for a refusal.
func hookRefusal(content string) (string, bool) {
	first, _, _ := strings.Cut(content, "\n")
	at := strings.Index(first, denialPrefix)
	if at < 0 || at > 100 {
		return "", false
	}
	return first[at:], true
}

func completed(w wire, line []byte) []event.Event {
	return []event.Event{event.Completed{
		Spend:        spend(line),
		Result:       w.Result,
		Structured:   w.StructuredOutput,
		IsError:      w.IsError,
		LimitReached: w.IsError && string(w.APIError) == `"usage_limit_reached"`,
		Cost:         w.TotalCostUSD,
		Turns:        w.NumTurns,
		Duration:     time.Duration(w.DurationMS) * time.Millisecond,
		Tokens:       tokens(w.Usage),
		Window:       contextWindow(w),
		Denied:       denied(w),
	}}
}

func contextWindow(w wire) int {
	window := 0
	for _, usage := range w.ModelUsage {
		window = max(window, usage.ContextWindow)
	}
	return window
}

func denied(w wire) []string {
	var tools []string
	for _, d := range w.PermissionDenials {
		tools = append(tools, d.ToolName)
	}
	return tools
}

func blocks(m *wireMessage) []wireBlock {
	if m == nil {
		return nil
	}
	var bs []wireBlock
	_ = json.Unmarshal(m.Content, &bs)
	return bs
}

func text(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []wireBlock
	_ = json.Unmarshal(raw, &parts)
	var out []string
	for _, p := range parts {
		out = append(out, p.Text)
	}
	return strings.Join(out, "\n")
}

func tokens(u wireUsage) event.Tokens {
	return event.Tokens{Input: u.InputTokens, Output: u.OutputTokens, CacheRead: u.CacheReadTokens, CacheWrite: u.CacheWriteTokens}
}
