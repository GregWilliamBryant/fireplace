package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func TestSpecsAreListed(t *testing.T) {
	// Even with colour available, output that is not a terminal stays plain.
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(profile) })
	t.Chdir(t.TempDir())
	listed := func() string {
		t.Helper()
		var out bytes.Buffer
		if err := listSpecs(&out, "."); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}

	if err := run([]string{"-specs"}); err == nil || errors.Is(err, errUsage) || !strings.Contains(err.Error(), "no .local folder") {
		t.Errorf("without .local: %v", err)
	}
	if err := os.MkdirAll(".local/specs", 0o700); err != nil {
		t.Fatal(err)
	}
	if got := listed(); got != "there are no specs in .local/specs\n" {
		t.Errorf("no specs: %q", got)
	}
	if err := run([]string{"-specs"}); err != nil {
		t.Errorf("no specs: %v", err)
	}
	for _, dir := range []string{".local/specs/broken", ".local/specs/demo"} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(".local/specs/demo/spec.md", []byte("**State:** Todo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	want := "○ demo    Todo  0/0 tasks  no milestone\n! broken  unreadable: no spec.md\n"
	if got := listed(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestSpecsTakesNothingElse(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"-specs", "do it"},
		{"-specs", "init"},
		{"-specs", "-mode", "reporting"},
		{"-specs", "-spec", "demo"},
		{"-specs", "-iterations", "3"},
		{"show me", "-specs"},
	} {
		if err := run(args); !errors.Is(err, errUsage) {
			t.Errorf("%q: %v", args, err)
		}
	}
}
