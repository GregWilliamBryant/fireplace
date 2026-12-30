package presentation

import (
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/compose"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

// What a loop's display holds, however long the run is.
const (
	heldActivities = 500
	heldBytes      = 8 << 20
	heldText       = 32 << 10
	heldOutput     = 8 << 10
	heldCalls      = 200
	keptTranscript = 5000 // lines of activity no longer held, kept for the end of the run
)

// bounded is e with its payloads cut to what a display will hold.
func bounded(e event.Event) event.Event {
	switch e := e.(type) {
	case event.TextDelta:
		e.Text = ends(e.Text, heldText)
		return e
	case event.ToolCalled:
		e.Input = boundedInput(e.Input)
		return e
	case event.ToolReturned:
		e.Content = ends(e.Content, heldOutput)
		return e
	case event.Completed:
		e.Result = ends(e.Result, heldText)
		if len(e.Structured) > heldText {
			e.Structured = nil
		}
		return e
	case event.Denied:
		e.Target, e.Reason = ends(e.Target, heldOutput), ends(e.Reason, heldOutput)
		return e
	}
	return e
}

// boundedInput is a call's input cut to what a display will hold. Its long
// values are cut rather than the JSON, which is still read for the call's target.
func boundedInput(input json.RawMessage) json.RawMessage {
	if len(input) <= heldOutput {
		return input
	}
	var fields map[string]any
	if json.Unmarshal(input, &fields) == nil {
		for key, value := range fields {
			if s, ok := value.(string); ok {
				fields[key] = ends(s, heldOutput/8)
			} else {
				delete(fields, key)
			}
		}
		if cut, err := json.Marshal(fields); err == nil && len(cut) <= 2*heldOutput {
			return cut
		}
	}
	return []byte(ends(string(input), heldOutput))
}

// ends is s, or its start and end if it is longer than limit.
func ends(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	head, tail := limit/8, len(s)-(limit-limit/8)
	for head > 0 && !utf8.RuneStart(s[head]) {
		head--
	}
	for tail < len(s) && !utf8.RuneStart(s[tail]) {
		tail++
	}
	return strings.Clone(s[:head] + "\n…\n" + s[tail:])
}

// trimLast keeps the activity still being added to within bounds.
func trimLast(t *compose.Timeline) {
	if len(t.Activities) == 0 {
		return
	}
	a := &t.Activities[len(t.Activities)-1]
	if len(a.Text) > 2*heldText {
		a.Text = ends(a.Text, heldText)
	}
	for len(a.Calls) > heldCalls && a.Calls[0].Returned {
		a.Calls = a.Calls[1:]
	}
}

func sizeOf(a activity.Activity) int {
	size := len(a.Text) + len(a.Structured)
	for _, c := range a.Calls {
		size += len(c.Input) + len(c.Output) + len(c.Target) + len(c.Path)
	}
	return size
}

// excess is how many of the oldest activities must go for the rest to be within
// bounds, allowing count activities. The newest is always kept.
func excess(acts []activity.Activity, count int) int {
	size := 0
	for i := len(acts) - 1; i >= 0; i-- {
		size += sizeOf(acts[i])
		if i < len(acts)-1 && (len(acts)-i > count || size > heldBytes) {
			return i + 1
		}
	}
	return 0
}
