package main

import (
	"errors"
	"flag"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/communication"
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

func TestUsageDocumentsSpec(t *testing.T) {
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = write
	runErr := run([]string{"-h"})
	os.Stderr = stderr
	_ = write.Close()
	usage, err := io.ReadAll(read)
	if err != nil || !errors.Is(runErr, flag.ErrHelp) {
		t.Fatal(runErr, err)
	}
	for _, want := range []string{"fp -spec name", "-spec string", "fp -specs", "  -specs\n"} {
		if !strings.Contains(string(usage), want) {
			t.Errorf("usage lacks %q:\n%s", want, usage)
		}
	}
}

func TestSpecFlagsAreChecked(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"-spec", "demo", "do it"},
		{"-spec", "demo", "init"},
		{"-spec", "demo", "-mode", "reporting"},
		{"fix it", "-spec", "demo"},
		{"fix", "it", "--spec=demo"},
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
	// After "--" everything is the message. An unknown -mode stops the run before
	// claude would be started.
	if err := run([]string{"-mode", "chatty", "--", "what", "does", "-spec", "do"}); err == nil || !strings.Contains(err.Error(), "unknown mode") {
		t.Errorf("a message after -- was not taken literally: %v", err)
	}
}
