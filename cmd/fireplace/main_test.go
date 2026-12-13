package main

import (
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
