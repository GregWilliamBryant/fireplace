package claude

import (
	"encoding/json"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

func refusals(t *testing.T, d *decoder, content string, isError bool) []event.Denied {
	t.Helper()
	d.decode([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"git push origin main"}}]}}`))
	line, err := json.Marshal(map[string]any{"type": "user", "message": map[string]any{"content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": "t1", "content": content, "is_error": isError},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var out []event.Denied
	for _, e := range d.decode(line) {
		if denied, ok := e.(event.Denied); ok {
			out = append(out, denied)
		}
	}
	return out
}

func TestHookRefusalIsReportedAsDenial(t *testing.T) {
	for _, content := range []string{
		"fp baseline: pushing to main is not allowed",
		"PreToolUse:Bash hook error: fp baseline: pushing to main is not allowed\nmore",
	} {
		got := refusals(t, newDecoder(), content, true)
		want := event.Denied{ID: "t1", Tool: "Bash", Target: "git push origin main", Reason: "fp baseline: pushing to main is not allowed"}
		if len(got) != 1 || got[0] != want {
			t.Errorf("%q: %+v", content, got)
		}
	}
}

func TestQuotedMarkerIsNotADenial(t *testing.T) {
	for content, isError := range map[string]bool{
		"fp baseline: quoted from a file":             false,
		"Exit code 1\nfp baseline: printed by a test": true,
		"some other failure":                          true,
	} {
		if got := refusals(t, newDecoder(), content, isError); len(got) != 0 {
			t.Errorf("%q: %+v", content, got)
		}
	}
}

func TestARefusalAlreadyReportedIsNotRepeated(t *testing.T) {
	d := newDecoder()
	d.decode([]byte(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}`))
	d.refused("t1")
	line := []byte(`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"fp baseline: no","is_error":true}]}}`)
	for _, e := range d.decode(line) {
		if _, ok := e.(event.Denied); ok {
			t.Error("reported twice")
		}
	}
}
