package loop_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

func TestFindSpec(t *testing.T) {
	root := t.TempDir()
	expect := func(name string, wanted ...string) {
		t.Helper()
		_, err := loop.Find(root, name)
		if len(wanted) == 0 && err != nil {
			t.Errorf("%q: %v", name, err)
		}
		for _, want := range wanted {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%q: got %v, want %q", name, err, want)
			}
		}
	}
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

	expect("demo", "no .local folder")
	write(".local/specs/notes.txt", "")
	expect("demo", `no spec "demo"`, "there are no specs")
	expect("notes.txt", "there are no specs")

	write(".local/specs/beta/spec.md", "**State:** Todo\n")
	write(".local/specs/alpha/spec.md", "no state line\n")
	write(".local/specs/empty/other.md", "")
	expect("beta")
	expect("demo", ".local/specs/demo/spec.md does not exist; specs: alpha, beta")
	expect("empty", "specs: alpha, beta")
	expect("alpha", "no **State:** line")

	// A spec.md outside .local/specs stays out of reach.
	write(".local/spec.md", "**State:** Todo\n")
	write("spec.md", "**State:** Todo\n")
	for _, name := range []string{"", ".", "..", "../..", "a/b", `a\b`, "/etc", "beta/", "c:beta"} {
		expect(name, "invalid spec name")
	}
	names, err := loop.Names(root)
	if err != nil || !slices.Equal(names, []string{"alpha", "beta"}) {
		t.Errorf("names %q, %v", names, err)
	}
}
