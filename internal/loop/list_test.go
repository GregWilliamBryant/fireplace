package loop_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

func TestListSpecs(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		path = filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := func() string {
		t.Helper()
		specs, err := loop.List(root)
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, s := range specs {
			done, total := s.Progress()
			lines = append(lines, strings.Join([]string{s.Name, s.State, s.Milestone, strconv.Itoa(done) + "/" + strconv.Itoa(total), s.Unreadable}, "|"))
		}
		return strings.Join(lines, "\n")
	}

	if _, err := loop.List(root); err == nil || !strings.Contains(err.Error(), "no .local folder") {
		t.Errorf("without .local: %v", err)
	}
	write(".local/other", "")
	if got := list(); got != "" {
		t.Errorf("without a specs folder: %q", got)
	}
	write(".local/specs/notes.txt", "")
	if got := list(); got != "" {
		t.Errorf("with only a file: %q", got)
	}

	write(".local/specs/a-done/spec.md", "**State:** Complete\n\n## Tasks\n\n- [X] T1\n")
	write(".local/specs/b-todo/spec.md", "# Spec\r\n\r\n**State:** Todo\r\n\r\n**Milestone:** [Spec discovery](/docs/project/design.md#roadmap)\r\n\r\n## Tasks\r\n\r\n- [ ] T1\r\n- [ ] T2\r\n")
	write(".local/specs/c-blocked/spec.md", "**State:** Blocked\n**Milestone:** Later\n")
	write(".local/specs/d-empty/notes.md", "")
	write(".local/specs/e-stateless/spec.md", "# Spec\n")
	write(".local/specs/f-blank/spec.md", "**State:**\n")
	write(".local/specs/g-folder/spec.md/x", "")
	write(".local/specs/y-underway/spec.md", "**State:** In progress\n\n## Tasks\n\n- [x] T1\n- [C] T2\n- [ ] no identifier\n\n## Outcomes\n\n- [X] T9\n")
	write(".local/specs/z-todo/spec.md", "**State:** Todo\n")

	want := []string{
		"y-underway|In progress||1/3|",
		"b-todo|Todo|Spec discovery|0/2|",
		"z-todo|Todo||0/0|",
		"c-blocked|Blocked|Later|0/0|",
		"d-empty|||0/0|no spec.md",
		"e-stateless|||0/0|spec.md has no **State:** line",
		"f-blank|||0/0|spec.md gives no state on its **State:** line",
		"g-folder|||0/0|cannot read spec.md: ",
		"a-done|Complete||1/1|",
	}
	got := strings.Split(list(), "\n")
	if len(got) != len(want) {
		t.Fatalf("got %d specs:\n%s", len(got), strings.Join(got, "\n"))
	}
	for i := range want {
		// The system words why a folder cannot be read as a file.
		if !strings.HasPrefix(got[i], want[i]) || !strings.HasSuffix(want[i], ": ") && got[i] != want[i] {
			t.Errorf("line %d: got %q, want %q", i, got[i], want[i])
		}
	}
}
