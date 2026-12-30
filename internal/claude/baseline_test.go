package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// settingsOf is the part of a settings file that installing touches.
type settingsOf struct {
	Model       string `json:"model"`
	Permissions struct {
		Allow []string `json:"allow"`
		Deny  []string `json:"deny"`
	} `json:"permissions"`
	Hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Command string `json:"command"`
		} `json:"hooks"`
	} `json:"hooks"`
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func parsed(t *testing.T, path string) (s settingsOf) {
	t.Helper()
	if err := json.Unmarshal([]byte(read(t, path)), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func put(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestInstallCreates(t *testing.T) {
	dir := t.TempDir()
	done, err := Install(dir)
	if err != nil || !done.Hooked || done.HookExists || done.Added == 0 {
		t.Fatalf("%+v %v", done, err)
	}
	s := parsed(t, done.Settings)
	for _, rule := range []string{"Bash(sudo *)", "Bash(git push * main)", "Read(~/.ssh/**)", "Edit(~/.netrc)"} {
		if !slices.Contains(s.Permissions.Deny, rule) {
			t.Errorf("missing %q", rule)
		}
	}
	for _, event := range []string{"PreToolUse", "PreSkillShellCommand"} {
		entries := s.Hooks[event]
		if len(entries) != 1 || entries[0].Matcher != "*" || entries[0].Hooks[0].Command != "fp hook" {
			t.Errorf("%s hook: %+v", event, entries)
		}
	}
	if len(s.Permissions.Allow) != 0 {
		t.Error("the baseline must not allow anything")
	}
	if rules, err := projectRules(dir); err != nil || len(rules) != 0 {
		t.Errorf("hook file: %v %v", rules, err)
	}
}

func TestInstallMergesWithoutRemoving(t *testing.T) {
	dir := t.TempDir()
	path := put(t, dir, ".claude/settings.json", `{
  "model": "opus",
  "big": 12345678901234567890,
  "permissions": {"allow": ["Bash(make *)"], "deny": ["Bash(rm *)", "Bash(sudo *)"], "ask": ["Edit"]},
  "hooks": {
    "PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "mine && theirs"}]}],
    "Stop": [{"hooks": [{"type": "command", "command": "done"}]}]
  }
}`)
	done, err := Install(dir)
	if err != nil || !done.Hooked || done.Added != len(denyRules())-1 {
		t.Fatalf("%+v %v", done, err)
	}
	s := parsed(t, path)
	if s.Model != "opus" || !slices.Equal(s.Permissions.Allow, []string{"Bash(make *)"}) ||
		!slices.Equal(s.Permissions.Deny[:2], []string{"Bash(rm *)", "Bash(sudo *)"}) {
		t.Errorf("existing entries changed: %+v", s)
	}
	if e := s.Hooks["PreToolUse"]; len(e) != 2 || e[0].Hooks[0].Command != "mine && theirs" || len(s.Hooks["Stop"]) != 1 {
		t.Errorf("hooks: %+v", s.Hooks)
	}
	for _, kept := range []string{"12345678901234567890", "mine && theirs", `"ask"`} {
		if !strings.Contains(read(t, path), kept) {
			t.Errorf("lost %q", kept)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("file mode widened: %v %v", info.Mode(), err)
	}
}

func TestInstallTwiceChangesNothing(t *testing.T) {
	dir := t.TempDir()
	done, err := Install(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Formatting of the project's choosing survives too.
	var compact bytes.Buffer
	if err := json.Compact(&compact, []byte(read(t, done.Settings))); err != nil {
		t.Fatal(err)
	}
	put(t, dir, ".claude/settings.json", compact.String())
	again, err := Install(dir)
	if err != nil || again.Hooked || again.Added != 0 || !again.HookExists {
		t.Fatalf("%+v %v", again, err)
	}
	if read(t, done.Settings) != compact.String() {
		t.Error("settings rewritten")
	}
}

func TestInstallLeavesAnExistingHookFile(t *testing.T) {
	dir := t.TempDir()
	mine := `{"deny": [{"match": "deploy"}]}`
	path := put(t, dir, ".claude/hooks/fp-guard.json", mine)
	done, err := Install(dir)
	if err != nil || !done.HookExists || read(t, path) != mine {
		t.Fatalf("%+v %v", done, err)
	}
}

func TestInstallRefusesWhatItCannotMerge(t *testing.T) {
	for _, content := range []string{
		"{", "[]", "null", `{} {}`, `{"permissions": []}`, `{"permissions": {"deny": "x"}}`,
		`{"hooks": 1}`, `{"hooks": {"PreToolUse": {}}}`,
	} {
		dir := t.TempDir()
		path := put(t, dir, ".claude/settings.json", content)
		if _, err := Install(dir); err == nil {
			t.Errorf("%s accepted", content)
		}
		if read(t, path) != content {
			t.Errorf("%s was changed", content)
		}
		if _, err := os.Stat(filepath.Join(dir, hookFile)); err == nil {
			t.Errorf("%s: hook file written despite the failure", content)
		}
	}
}

func hookReply(t *testing.T, input string) (decision, reason string) {
	t.Helper()
	var out bytes.Buffer
	if err := Hook(strings.NewReader(input), &out, nil); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return "", ""
	}
	var reply struct {
		Output struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Reason   string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil || reply.Output.Event != "PreToolUse" {
		t.Fatal(out.String(), err)
	}
	return reply.Output.Decision, reply.Output.Reason
}

func TestHookOnlyEverDenies(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_PROJECT_DIR", dir)
	put(t, dir, ".claude/hooks/fp-guard.json", `{"deny": [{"action": "run", "match": "^make deploy", "reason": "ask first"}]}`)
	call := func(tool string, input map[string]string) string {
		data, err := json.Marshal(map[string]any{"tool_name": tool, "tool_input": input, "cwd": dir})
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, input := range []string{
		call("Bash", map[string]string{"command": "go test ./..."}),
		call("Bash", map[string]string{"command": "touch /tmp/outside"}), // only unattended runs are confined
		call("Write", map[string]string{"file_path": ".claude/settings.json"}),
		call("mcp__mail__send", map[string]string{}),
		call("AskUserQuestion", map[string]string{}),
	} {
		if d, reason := hookReply(t, input); d != "" {
			t.Errorf("%s: %s %s", input, d, reason)
		}
	}
	for input, why := range map[string]string{
		call("Bash", map[string]string{"command": "git push origin main"}): "main",
		call("Bash", map[string]string{"command": "make deploy"}):          "ask first",
		call("Read", map[string]string{"file_path": "~/.ssh/id_rsa"}):      "credentials",
		call("Grep", map[string]string{"path": "~/.aws"}):                  "credentials",
		"not json":                              "cannot be checked",
		`{}`:                                    "cannot be checked",
		`{"tool_name":"Bash"}`:                  "cannot be checked",
		`{"tool_name":"Bash","tool_input":"x"}`: "cannot be checked",
	} {
		if d, reason := hookReply(t, input); d != "deny" || !strings.HasPrefix(reason, denialPrefix) || !strings.Contains(reason, why) {
			t.Errorf("%s: %q %q", input, d, reason)
		}
	}
}

func TestHookRefusesABrokenRulesFile(t *testing.T) {
	for _, content := range []string{"{", `{"denny": []}`, `{"deny": [{"match": "("}]}`} {
		dir := t.TempDir()
		t.Setenv("CLAUDE_PROJECT_DIR", dir)
		put(t, dir, ".claude/hooks/fp-guard.json", content)
		if d, _ := hookReply(t, `{"tool_name":"Bash","tool_input":{"command":"ls"}}`); d != "deny" {
			t.Errorf("%s: allowed", content)
		}
	}
}
