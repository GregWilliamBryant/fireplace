package danger

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestRecordLinksIndexAndDetail(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	input := `{"command":"TOKEN=hunter2 rm -rf /srv/data"}`
	err := s.Record(Danger{
		Tool: "Bash", Rule: "recursive-delete",
		Subject: "TOKEN=hunter2 rm -rf /srv/data", Input: input,
	})
	if err != nil {
		t.Fatal(err)
	}
	var e Entry
	var d Detail
	read := func(name string, into any) {
		data, err := os.ReadFile(filepath.Join(s.Dir, name))
		if err == nil {
			err = json.Unmarshal(data, into)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	read("index.jsonl", &e)
	read(e.Detail, &d)
	if e.Summary != "Bash refused by recursive-delete: rm" {
		t.Errorf("summary %q", e.Summary)
	}
	if d.ID != e.ID || d.Input != input {
		t.Errorf("detail %+v", d)
	}
}
