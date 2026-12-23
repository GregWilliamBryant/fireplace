package communication

import (
	"strings"
	"testing"
)

func TestLoopPrompt(t *testing.T) {
	prompt := Loop(".local/specs/demo/spec.md")
	for _, want := range []string{
		"`.local/specs/demo/spec.md`",
		"`AGENTS.md`",
		"`docs/agents/autonomous-loop.md`",
		"Work synchronously",
		"sub-agent only when the specification explicitly requires",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt lacks %q", want)
		}
	}
	lines := strings.Split(prompt, "\n")
	if last := lines[len(lines)-1]; !strings.Contains(last, "promotion") {
		t.Errorf("the prompt does not end with the promotion step: %q", last)
	}
}
