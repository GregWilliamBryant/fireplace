package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDryRunShowsTheOrderAndStartsNothing(t *testing.T) {
	root := t.TempDir()
	for name, content := range map[string]string{
		"one": "**State:** Todo\n",
		"two": "**State:** Todo\n**After:** gone\x1b[2J\n",
	} {
		dir := filepath.Join(root, ".local", "specs", name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if err := planAuto(&out, root); err != nil {
		t.Fatal(err)
	}
	want := "1. one · Todo · no roadmap milestone\nskip two · After names gone[2J, which does not exist\n"
	if out.String() != want {
		t.Errorf("got %q", out.String())
	}
	t.Chdir(root)
	if err := run([]string{"-auto", "-dry-run"}); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".local", "tools")); !os.IsNotExist(err) {
		t.Errorf("a dry run wrote: %v", err)
	}
	for _, args := range [][]string{
		{"-dry-run"},
		{"-auto", "-spec", "one"},
		{"-auto", "message"},
		{"-auto", "-specs"},
		{"message", "more", "-auto"},
	} {
		if err := run(args); err == nil || !strings.Contains(err.Error(), "invalid usage") {
			t.Errorf("fp %v: %v", args, err)
		}
	}
}

func TestAutoReportsARunThatCannotStart(t *testing.T) {
	root := t.TempDir() // not a git repository
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	dir := filepath.Join(root, ".local", "specs", "one")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte("**State:** Todo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := runAuto(t.Context(), &out, root, 1)
	if err == nil || !strings.HasPrefix(err.Error(), "FAIL") {
		t.Errorf("%v", err)
	}
	for _, want := range []string{"auto run ended: the working tree could not be checked", "\n  not attempted: one · not reached"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is not in %q", want, out.String())
		}
	}
}
