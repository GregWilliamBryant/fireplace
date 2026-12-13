package main

import (
	"errors"
	"strings"
	"testing"

	"fireplace/internal/communication"
)

func TestModeFollowsHowItWasRun(t *testing.T) {
	cases := []struct {
		name, message, requested string
		want                     communication.Mode
		wantErr                  bool
	}{
		{"bare chat is interactive", "", "", communication.Interactive, false},
		{"command line message is unattended", "fix the build", "", communication.Unattended, false},
		{"explicit mode wins over a message", "review this", "reporting", communication.Reporting, false},
		{"explicit mode applies to chat", "", "reporting", communication.Reporting, false},
		{"unknown mode is rejected", "x", "chatty", "", true},
	}
	for _, c := range cases {
		got, err := modeFor(c.message, c.requested)
		if (err != nil) != c.wantErr || got != c.want {
			t.Errorf("%s: got %q, %v", c.name, got, err)
		}
	}
}

func TestSpecFlagsAreChecked(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"-spec", "demo", "do it"},
		{"-spec", "demo", "init"},
		{"-spec", "demo", "-mode", "reporting"},
		{"-iterations", "3"},
		{"-spec", "demo", "-iterations", "0"},
	} {
		if err := run(args); !errors.Is(err, errUsage) {
			t.Errorf("%q: %v", args, err)
		}
	}
	for _, name := range []string{"demo", "../demo", ""} {
		if err := run([]string{"-spec", name}); err == nil || errors.Is(err, errUsage) || !strings.Contains(err.Error(), "spec") {
			t.Errorf("%q: %v", name, err)
		}
	}
}
