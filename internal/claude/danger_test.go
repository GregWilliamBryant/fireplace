package claude

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

type fakeRecorder struct {
	record func(danger.Danger) error
	checks []danger.Check
}

func (f *fakeRecorder) Record(d danger.Danger) error { return f.record(d) }

func (f *fakeRecorder) Checked(c danger.Check) error {
	f.checks = append(f.checks, c)
	return nil
}

func TestGateRecordsEachDenialOnce(t *testing.T) {
	root := t.TempDir()
	engine, err := policy.New(root, t.TempDir(), protected, nil)
	if err != nil {
		t.Fatal(err)
	}
	var got []danger.Danger
	var fail error
	rec := &fakeRecorder{record: func(d danger.Danger) error { got = append(got, d); return fail }}
	g := &gate{
		engine: engine, log: policy.NewLog(filepath.Join(root, "log")), dir: root, root: root,
		danger: rec,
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
	// Both calls are counted once, the allowed one too.
	if len(rec.checks) != 2 || rec.checks[1].Session != "s" || rec.checks[1].Mode != "unattended" {
		t.Errorf("checks: %+v", rec.checks)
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

func TestHookRecordsWhatTheGateDoesNot(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", root)
	call := func(event, command string) string {
		return `{"hook_event_name":"` + event + `","tool_name":"Bash","tool_input":{"command":"` + command +
			`"},"session_id":"s","transcript_path":"/t.jsonl","tool_use_id":"c"}`
	}
	var got []danger.Danger
	rec := &fakeRecorder{}
	run := func(input string, fail error) string {
		rec.record = func(d danger.Danger) error { got = append(got, d); return fail }
		var out strings.Builder
		err := Hook(strings.NewReader(input), &out, rec)
		if err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	denied := call("PreToolUse", "git push origin main")

	t.Setenv(governedEnv, "")
	run(call("PreToolUse", "ls"), nil)
	run(denied, nil)
	if len(got) != 1 {
		t.Fatalf("recorded %d dangers, want 1", len(got))
	}
	if len(rec.checks) != 2 || rec.checks[0].Project != root || rec.checks[0].Mode != "attended" {
		t.Errorf("checks: %+v", rec.checks)
	}
	d := got[0]
	if d.Project != root || d.Session != "s" || d.Transcript != "/t.jsonl" || d.CallID != "c" || d.Mode != "attended" ||
		d.Rule == "" || d.Risk == "" || d.Message == "" || d.Input != `{"command":"git push origin main"}` {
		t.Errorf("%+v", d)
	}
	if reply := run(denied, errors.New("disk full")); !strings.Contains(reply, `"deny"`) || !strings.Contains(reply, "disk full") {
		t.Errorf("%s", reply)
	}
	got = nil
	run("not json", nil)
	if len(got) != 1 || got[0].Input != "not json" {
		t.Errorf("%+v", got)
	}

	got = nil
	t.Setenv(governedEnv, "1")
	run(denied, nil)
	run(call("PreSkillShellCommand", "git push origin main"), nil)
	if len(got) != 1 || got[0].Mode != "unattended" {
		t.Errorf("%+v", got)
	}
}
