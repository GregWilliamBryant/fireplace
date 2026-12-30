package transcript

import (
	"strings"
	"testing"
)

func TestReadScalesPartsToLastCall(t *testing.T) {
	in := `{"type":"attachment","attachment":{"type":"instructions"}}
{"type":"user","message":{"content":"hello"}}
not json
{"type":"assistant","message":{"content":[],"usage":{"input_tokens":10,"cache_read_input_tokens":60,"cache_creation_input_tokens":30}}}
`
	c, err := Read(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if c.Read != 60 || c.Write != 30 || c.Uncached != 10 || len(c.Parts) != 3 {
		t.Fatalf("got %+v", c)
	}
	sum := 0
	for _, p := range c.Parts {
		sum += p.Tokens
	}
	if sum < 97 || sum > 100 {
		t.Errorf("parts sum to %d, want about 100", sum)
	}
}

func TestReadWithoutUsageFails(t *testing.T) {
	if _, err := Read(strings.NewReader(`{"type":"user","message":{"content":"x"}}`)); err == nil {
		t.Error("want error")
	}
}

func TestPath(t *testing.T) {
	if got := Path("/h", "/a/b.c", "id"); got != "/h/.claude/projects/-a-b-c/id.jsonl" {
		t.Error(got)
	}
}
