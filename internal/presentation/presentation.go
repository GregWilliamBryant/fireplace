package presentation

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

type Conversation interface {
	Send(prompt string) error
	Events() <-chan event.Event
}

type Options struct {
	Prompt      string
	Interactive bool
	// Terminal is whether output is a terminal. Slash commands need one.
	Terminal bool
	// Specs is what /specs lists and starts.
	Specs  SpecSource
	Mode   string
	Pacing Pacing
	// Usage, if set, is where the plan's usage is read from to be shown, with
	// Context.
	Usage   UsageSource
	Context context.Context
}

func Run(conv Conversation, opts Options) error {
	program := tea.NewProgram(newModel(conv, opts, time.Now), tea.WithAltScreen())
	final, err := program.Run()
	if err != nil {
		return err
	}
	fmt.Println(final.(model).transcript())
	return nil
}
