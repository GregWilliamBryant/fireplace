package presentation

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestStatusBarDropsTheLeastImportantZoneFirst(t *testing.T) {
	zones := []zone{
		{text("identity", plainFill), 0},
		{text("activity", plainFill), 0},
		{text("usage", plainFill), 2},
		{text("clock", plainFill), 1},
	}
	cases := map[int]string{
		100: "identity │ activity │ usage │ clock",
		30:  "identity │ activity │ clock",
		20:  "identity │ activity",
	}
	for width, want := range cases {
		if got := statusBar(zones, width); got != want {
			t.Errorf("width %d: %q", width, got)
		}
	}
	if got := statusBar(zones, 10); lipgloss.Width(got) > 10 {
		t.Errorf("%q", got)
	}
}

func TestTitleFillsTheWidth(t *testing.T) {
	if got := title(30); lipgloss.Width(got) != 30 || !strings.HasPrefix(got, "fireplace") {
		t.Errorf("%q", got)
	}
}
