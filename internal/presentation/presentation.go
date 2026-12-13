package presentation

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"fireplace/internal/event"
)

type Conversation interface {
	Send(prompt string) error
	Events() <-chan event.Event
}

type Options struct {
	Prompt      string
	Interactive bool
	Mode        string
	Pacing      Pacing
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
