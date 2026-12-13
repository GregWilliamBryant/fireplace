package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// fakeClaude takes one turn, marks a task in progress and reports another.
const fakeClaude = `#!/bin/sh
case "$1" in
--help) echo '--permission-prompts <target>'; exit ;;
--version) echo '2.2.0 (Claude Code)'; exit ;;
esac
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
	cfg, err := json.Marshal(map[string]string{"path": claudePath})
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
	run := func() []string {
		var out bytes.Buffer
		err := runSpec(context.Background(), &out, root, "demo", 1)
		if err == nil || !strings.Contains(err.Error(), "iteration limit") {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return strings.Split(strings.TrimSpace(times.ReplaceAllString(out.String(), "Ns")), "\n")
	}
	want := []string{
		"◆ demo · no task · iteration 1/1 · spec Ns",
		"iteration 1 · progress · T1 · worked · Ns",
		"iteration 1 · spec.md is taken over the report: the report names task T2 but spec.md shows T1",
		"◆ demo · T1 · iteration 1/1 · attempt 1 · task Ns · spec Ns",
	}
	if got := run(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("first run:\n%s", strings.Join(got, "\n"))
	}
	// The next run carries on from what was recorded.
	if got := run(); got[0] != "◆ demo · T1 · iteration 1/1 · attempt 2 · task Ns · spec Ns" {
		t.Errorf("second run:\n%s", strings.Join(got, "\n"))
	}
}
