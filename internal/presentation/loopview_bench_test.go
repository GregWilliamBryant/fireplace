package presentation

import (
	"fmt"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

// A frame of a loop's display holding as much as it will.
func BenchmarkFullLoopView(b *testing.B) {
	s := newSteppedLoop(nil, 160, 50)
	s.iteration(1, "T1")
	text := strings.Repeat("some words of a message ", 80)
	for i := 0; len(s.model.earlier) == 0; i++ {
		s.events(toolCall(fmt.Sprint(i), "Bash", `{"command":"make"}`, text)...)
		s.events(event.TextDelta{Text: text}, event.MessageEnded{})
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = s.model.View()
	}
}
