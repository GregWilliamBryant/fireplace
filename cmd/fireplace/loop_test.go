package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// fakeClaude takes one turn, marks a task in progress and reports another.
const fakeClaude = `#!/bin/sh
case "$1" in
--help) echo '--permission-prompts <target>'; exit ;;
--version) echo '2.2.0 (Claude Code)'; exit ;;
esac
case "$*" in *--no-session-persistence*)
	echo '{"type":"control_response","response":{"subtype":"success","response":{"rate_limits":{"five_hour":{"utilization":12,"resets_at":"2999-01-01T00:00:00Z"}}}}}'
	exit ;;
esac
printf '%s\0' "$@" > .local/args
read line
echo '{"type":"control_response","response":{"subtype":"success","request_id":"fp-initialize","response":{}}}'
read line
printf '**State:** In progress\n\n## Tasks\n\n- [P] T1 - a\n- [ ] T2 - b\n' > .local/specs/demo/spec.md
echo '{"type":"result","subtype":"success","result":"","structured_output":{"schema_version":1,"outcome":"progress","task":"T2","markers":[],"summary":"worked"}}'
cat >/dev/null
`

func TestPipedRunPrintsTheHeaderAtEachBoundary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script")
	}
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", home)
	claudePath := filepath.Join(home, "claude")
	cfg, err := json.Marshal(map[string]any{"path": claudePath, "args": []string{"--model", "opus"}})
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{
		claudePath: fakeClaude,
		filepath.Join(root, ".local", "tools", "fireplace", "config-local.json"): string(cfg),
		filepath.Join(root, ".local", "specs", "demo", "spec.md"):                "**State:** In progress\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	times := regexp.MustCompile(`\d+\.\ds`)
	resets := regexp.MustCompile(`resets \w+ \d\d:\d\d`) // in the local time zone
	piped := func() []string {
		var out bytes.Buffer
		err := runSpec(context.Background(), &out, root, "demo", 1)
		if err == nil || !strings.Contains(err.Error(), "iteration limit") {
			t.Fatalf("%v\n%s", err, out.String())
		}
		text := resets.ReplaceAllString(times.ReplaceAllString(out.String(), "Ns"), "resets then")
		return strings.Split(strings.TrimSpace(text), "\n")
	}
	want := []string{
		`-spec uses Claude's default model: --model in config "args" is not passed`,
		"◆ demo · no task · iteration 1/1 · spec Ns",
		"5h 12% resets then · week usage unknown",
		"✓ Done · 0 turns · $0.0000 · Ns",
		"iteration 1 · progress · T1 · worked · Ns",
		"iteration 1 · spec.md is taken over the report: the report names task T2 but spec.md shows T1",
		"◆ demo · T1 · iteration 1/1 · attempt 1 · task Ns · spec Ns",
		"5h 12% resets then · week usage unknown",
	}
	if got := piped(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("first run:\n%s", strings.Join(got, "\n"))
	}
	logged, err := os.ReadFile(filepath.Join(root, ".local", "tools", "fireplace", "loop.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), `"five_hour":{"before":{"used":12,"resets_at":"2999-01-01T00:00:00Z"},"after":{}}`) {
		t.Errorf("usage was not recorded:\n%s", logged)
	}
	sent, err := os.ReadFile(filepath.Join(root, ".local", "args"))
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Split(string(sent), "\x00")
	if slices.Contains(args, "--model") || slices.Contains(args, "opus") {
		t.Errorf("a model was passed: %q", args)
	}
	i := slices.Index(args, "--append-system-prompt")
	if i < 0 {
		t.Fatalf("no prompt in %q", args)
	}
	lines := strings.Split(args[i+1], "\n")
	if !strings.Contains(args[i+1], "`.local/specs/demo/spec.md`") || !strings.Contains(lines[len(lines)-1], "promotion") {
		t.Errorf("the prompt does not name the spec and end with promotion:\n%s", args[i+1])
	}
	// The next run carries on from what was recorded.
	if got := piped(); got[1] != "◆ demo · T1 · iteration 1/1 · attempt 2 · task Ns · spec Ns" {
		t.Errorf("second run:\n%s", strings.Join(got, "\n"))
	}
	// The command line reaches the same loop from the working directory.
	t.Chdir(root)
	if err := run([]string{"-spec", "demo", "-iterations", "1"}); err == nil || !strings.Contains(err.Error(), "iteration limit") {
		t.Errorf("fp -spec demo: %v", err)
	}
}
