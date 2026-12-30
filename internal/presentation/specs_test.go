package presentation

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

func TestSpecListMarksUnfinishedSpecs(t *testing.T) {
	profile := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	defer lipgloss.SetColorProfile(profile)
	specs := []loop.Listed{
		{Name: "underway", Document: loop.Document{State: "In progress", Milestone: "Discovery", Tasks: []loop.Task{{Marker: "[X]"}, {Marker: "[ ]"}}}},
		{Name: "next", Document: loop.Document{State: "Todo"}},
		{Name: "bad\x1b[2J", Unreadable: "no spec.md"},
		{Name: "done", Document: loop.Document{State: "Complete", Milestone: "Discovery\x07", Tasks: []loop.Task{{Marker: "[X]"}}}},
	}
	want := "● underway  In progress  1/2 tasks  Discovery\n" +
		"○ next      Todo         0/0 tasks  no milestone\n" +
		"! bad[2J    unreadable: no spec.md\n" +
		"✓ done      Complete     1/1 tasks  Discovery\n"
	if got := SpecList(specs, false); got != want {
		t.Errorf("plain:\n%q\nwant\n%q", got, want)
	}
	lines := strings.Split(SpecList(specs, true), "\n")
	underway, done := promptStyle.Render("● underway"), mutedStyle.Render("✓ done      Complete     1/1 tasks  Discovery")
	if !strings.HasPrefix(lines[0], underway) || lines[3] != done || !strings.Contains(underway, "\x1b[") {
		t.Errorf("styled:\n%q", lines)
	}
}
