package claude

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"fireplace/internal/danger"
	"fireplace/internal/policy"
)

func TestGateRecordsEachDenialOnce(t *testing.T) {
	root := t.TempDir()
	engine, err := policy.New(root, t.TempDir(), protected, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []danger.Danger
	var fail error
	g := &gate{
		engine: engine, log: policy.NewLog(filepath.Join(root, "log")), dir: root, root: root,
		danger: func(d danger.Danger) error { got = append(got, d); return fail },
	}
	ask := func(line string) string {
		reply, _, _ := g.answer([]byte(line))
		return string(reply)
	}
	ask(`{"type":"control_request","request":{"subtype":"can_use_tool","tool_name":"Read","input":{"file_path":"a"},"tool_use_id":"ok"}}`)
	ask(`{"type":"control_request","request":{"subtype":"hook_callback","input":{"tool_name":"Write","tool_input":{"file_path":"/etc/x"},"tool_use_id":"t","session_id":"s","transcript_path":"/t.jsonl"}}}`)
	ask(`{"type":"control_request","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"/etc/x"},"tool_use_id":"t"}}`)
	if len(got) != 1 {
		t.Fatalf("recorded %d dangers, want 1", len(got))
	}
	d := got[0]
	if d.Project != root || d.Session != "s" || d.Transcript != "/t.jsonl" || d.CallID != "t" || d.Mode != "unattended" ||
		d.Rule == "" || d.Risk == "" || d.Message == "" || d.Input != `{"file_path":"/etc/x"}` {
		t.Errorf("%+v", d)
	}

	fail = errors.New("disk full")
	for _, id := range []string{"u", "v"} {
		reply := ask(`{"type":"control_request","request":{"subtype":"can_use_tool","tool_name":"Write","input":{"file_path":"/etc/x"},"tool_use_id":"` + id + `"}}`)
		if !strings.Contains(reply, `"behavior":"deny"`) {
			t.Errorf("%s", reply)
		}
		if id == "u" && !strings.Contains(g.warning, "disk full") {
			t.Errorf("warning %q", g.warning)
		}
		if id == "v" && g.warning != "" {
			t.Errorf("reported twice: %q", g.warning)
		}
		g.warning = ""
	}
}
