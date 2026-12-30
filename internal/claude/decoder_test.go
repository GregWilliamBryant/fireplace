package claude

import (
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

func TestDecodesTextAndContext(t *testing.T) {
	d := newDecoder()
	start := d.decode([]byte(`{"type":"stream_event","event":{"type":"message_start","message":{"usage":{"input_tokens":2,"cache_read_input_tokens":10,"cache_creation_input_tokens":5,"output_tokens":1}}}}`))
	used, ok := start[0].(event.ContextUsed)
	if !ok || used.Tokens.Context() != 17 {
		t.Fatalf("want context 17, got %#v", start)
	}
	text := d.decode([]byte(`{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"hi"}}}`))
	if got, ok := text[0].(event.TextDelta); !ok || got.Text != "hi" {
		t.Fatalf("want text delta, got %#v", text)
	}
}

func TestHidesStructuredOutputToolTraffic(t *testing.T) {
	d := newDecoder()
	call := d.decode([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"StructuredOutput","input":{}}]}}`))
	ret := d.decode([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]}}`))
	if len(call) != 0 || len(ret) != 0 {
		t.Fatalf("expected structured output plumbing hidden, got %#v %#v", call, ret)
	}
}

func TestDecodesToolRoundTrip(t *testing.T) {
	d := newDecoder()
	call := d.decode([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`))
	ret := d.decode([]byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"a\nb","is_error":false}]}}`))
	if c, ok := call[0].(event.ToolCalled); !ok || c.Name != "Bash" {
		t.Fatalf("want Bash call, got %#v", call)
	}
	if r, ok := ret[0].(event.ToolReturned); !ok || r.Content != "a\nb" {
		t.Fatalf("want tool result, got %#v", ret)
	}
}

func TestDecodesStatusAndCompaction(t *testing.T) {
	d := newDecoder()
	status := d.decode([]byte(`{"type":"system","subtype":"status","status":"requesting"}`))
	if got, ok := status[0].(event.StatusChanged); !ok || got.State != "requesting" {
		t.Fatalf("got %#v", status)
	}
	compacted := d.decode([]byte(`{"type":"system","subtype":"compact_boundary","compact_metadata":{"trigger":"auto","pre_tokens":900}}`))
	if got, ok := compacted[0].(event.Compacted); !ok || got.Before != 900 || got.Trigger != "auto" {
		t.Fatalf("got %#v", compacted)
	}
}

func TestCompletionCarriesWindowAndDenials(t *testing.T) {
	d := newDecoder()
	done := d.decode([]byte(`{"type":"result","total_cost_usd":0.5,"num_turns":2,"duration_ms":1500,"modelUsage":{"m":{"contextWindow":1000000}},"permission_denials":[{"tool_name":"Write"}]}`))
	got, ok := done[0].(event.Completed)
	if !ok || got.Window != 1_000_000 || len(got.Denied) != 1 || got.Denied[0] != "Write" || got.Cost != 0.5 {
		t.Fatalf("got %#v", done)
	}
}
