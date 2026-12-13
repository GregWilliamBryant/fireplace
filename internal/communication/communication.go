package communication

import (
	"embed"
	"fmt"
	"strings"
)

//go:embed text/*.md
var texts embed.FS

type Mode string

const (
	Interactive Mode = "interactive"
	Reporting   Mode = "reporting"
	Unattended  Mode = "unattended"
)

func Parse(name string) (Mode, error) {
	switch mode := Mode(strings.ToLower(strings.TrimSpace(name))); mode {
	case Interactive, Reporting, Unattended:
		return mode, nil
	}
	return "", fmt.Errorf("unknown mode %q: use interactive, reporting or unattended", name)
}

func Protocol(mode Mode, structured bool) string {
	parts := []string{read("common"), read(string(mode))}
	if structured {
		parts = append(parts, read("structured"))
	}
	return strings.Join(parts, "\n\n")
}

// Governed tells an agent how to work in a run where every tool call is checked.
func Governed() string { return read("governed") }

// Loop tells an agent that it is one iteration of a loop.
func Loop() string { return read("loop") }

func read(name string) string {
	data, err := texts.ReadFile("text/" + name + ".md")
	if err != nil {
		panic(fmt.Sprintf("communication: missing text %q", name))
	}
	return strings.TrimSpace(string(data))
}
