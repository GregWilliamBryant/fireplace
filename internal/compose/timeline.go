package compose

import (
	"fmt"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

type Timeline struct {
	Activities []activity.Activity
	Session    activity.Session
	pending    map[string]int
	nextID     int
}

func New() *Timeline { return &Timeline{pending: map[string]int{}} }

func (t *Timeline) Submit(text string, at time.Time) {
	t.closeStream(at)
	for i := range t.Activities {
		t.Activities[i].Pinned = false
	}
	t.instant(activity.Prompt, text, false, at)
}

// Divide starts the activity of a new session, and returns the ID of the
// divider that opens it.
func (t *Timeline) Divide(text string, at time.Time) int {
	t.Settle(at)
	t.Session = activity.Session{}
	t.instant(activity.Boundary, text, false, at)
	t.Activities[len(t.Activities)-1].Pinned = true
	return t.nextID
}

// Note adds a boundary line, such as how a session ended.
func (t *Timeline) Note(text string, failed bool, at time.Time) {
	t.Settle(at)
	t.instant(activity.Boundary, text, failed, at)
	t.Activities[len(t.Activities)-1].Pinned = true
}

// Retitle replaces the text of an activity, if it is still held.
func (t *Timeline) Retitle(id int, text string) {
	for i := len(t.Activities) - 1; i >= 0; i-- {
		if t.Activities[i].ID == id {
			t.Activities[i].Text = text
			return
		}
	}
}

// Settle closes whatever a session left open: nothing more will arrive for it.
func (t *Timeline) Settle(at time.Time) {
	t.closeStream(at)
	for id, i := range t.pending {
		delete(t.pending, id)
		a := &t.Activities[i]
		for c := range a.Calls {
			a.Calls[c].Returned = true
		}
		a.Finished, a.Updated = at, at
	}
}

// Drop forgets the oldest n activities.
func (t *Timeline) Drop(n int) {
	t.Activities = append([]activity.Activity(nil), t.Activities[n:]...)
	for id, i := range t.pending {
		if i < n {
			delete(t.pending, id)
		} else {
			t.pending[id] = i - n
		}
	}
}

func (t *Timeline) Apply(e event.Event, at time.Time) {
	switch e := e.(type) {
	case event.SessionStarted:
		t.Session.Model = e.Model
	case event.StatusChanged:
		t.Session.State = e.State
	case event.ContextUsed:
		t.Session.Context = e.Tokens.Context()
		t.Session.Cache = activity.Cache{Read: e.Tokens.CacheRead, Write: e.Tokens.CacheWrite, Uncached: e.Tokens.Input}
	case event.ThinkingDelta:
		t.stream(activity.Thinking, "", at)
	case event.TextDelta:
		t.stream(activity.Message, e.Text, at)
	case event.MessageEnded:
		t.closeStream(at)
	case event.ToolCalled:
		t.called(e, at)
	case event.ToolReturned:
		t.returned(e, at)
	case event.Compacted:
		t.compacted(e, at)
	case event.Completed:
		t.completed(e, at)
	case event.Failed:
		t.failed(e, at)
	case event.Denied:
		t.denied(e, at)
	}
}

func (t *Timeline) stream(kind activity.Kind, text string, at time.Time) {
	last := t.last()
	if last == nil || last.Kind != kind || !last.Open {
		t.closeStream(at)
		i := t.open(kind, at)
		t.Activities[i].Open = true
		last = &t.Activities[i]
	}
	last.Text += text
	last.Updated = at
}

func (t *Timeline) closeStream(at time.Time) {
	last := t.last()
	if last == nil || !last.Open {
		return
	}
	if last.Kind == activity.Message && strings.TrimSpace(last.Text) == "" {
		t.Activities = t.Activities[:len(t.Activities)-1]
		return
	}
	last.Open = false
	last.Finished = at
	last.Updated = at
}

func (t *Timeline) called(e event.ToolCalled, at time.Time) {
	t.closeStream(at)
	kind := kindOf(e.Name)
	call := callOf(e.ID, e.Name, e.Input)
	last := t.last()
	if last != nil && last.Kind == kind && !last.Pinned {
		last.Calls = append(last.Calls, call)
		last.Finished = time.Time{}
		last.Updated = at
		t.pending[e.ID] = len(t.Activities) - 1
		return
	}
	i := t.open(kind, at)
	t.Activities[i].Calls = []activity.Call{call}
	t.pending[e.ID] = i
}

func (t *Timeline) returned(e event.ToolReturned, at time.Time) {
	i, ok := t.pending[e.ID]
	if !ok {
		return
	}
	delete(t.pending, e.ID)
	a := &t.Activities[i]
	for c := range a.Calls {
		if a.Calls[c].ID == e.ID {
			a.Calls[c].Output = e.Content
			a.Calls[c].IsError = e.IsError
			a.Calls[c].Returned = true
		}
	}
	a.Updated = at
	if a.Pending() == 0 {
		a.Finished = at
	}
}

func (t *Timeline) compacted(e event.Compacted, at time.Time) {
	t.closeStream(at)
	t.Session.Compactions++
	text := "Context compacted"
	if e.Before > 0 {
		text = fmt.Sprintf("Context compacted · was %d tokens", e.Before)
	}
	t.instant(activity.Notice, text, false, at)
}

func (t *Timeline) completed(e event.Completed, at time.Time) {
	t.closeStream(at)
	turnCost := e.Cost - t.Session.Cost
	t.Session.Cost = e.Cost
	t.Session.Turns += e.Turns
	t.Session.State = ""
	if e.Window > 0 {
		t.Session.Window = e.Window
	}
	if len(e.Structured) == 0 {
		t.pinAnswer()
	}
	i := t.open(activity.Result, at)
	a := &t.Activities[i]
	a.Structured = e.Structured
	a.Failed = e.IsError
	a.Pinned = true
	a.Finished = at
	if e.IsError {
		a.Text = e.Result
	}
	a.Outcome = &activity.Outcome{Turns: e.Turns, Tokens: e.Tokens, Cost: turnCost, Duration: e.Duration, Denied: e.Denied}
}

func (t *Timeline) failed(e event.Failed, at time.Time) {
	t.closeStream(at)
	t.Session.State = ""
	t.instant(activity.Notice, e.Err.Error(), true, at)
	t.Activities[len(t.Activities)-1].Pinned = true
}

// denied keeps a refused call in view, with what was tried and why not.
func (t *Timeline) denied(e event.Denied, at time.Time) {
	t.closeStream(at)
	text := "fp denied " + e.Tool
	if target := strings.Join(strings.Fields(e.Target), " "); target != "" {
		text += ": " + target
	}
	t.instant(activity.Danger, text+"\n"+e.Reason, true, at)
	t.Activities[len(t.Activities)-1].Pinned = true
}

func (t *Timeline) pinAnswer() {
	for i := len(t.Activities) - 1; i >= 0; i-- {
		switch t.Activities[i].Kind {
		case activity.Message:
			t.Activities[i].Pinned = true
			return
		case activity.Prompt:
			return
		}
	}
}

func (t *Timeline) instant(kind activity.Kind, text string, failed bool, at time.Time) {
	i := t.open(kind, at)
	t.Activities[i].Text = text
	t.Activities[i].Failed = failed
	t.Activities[i].Finished = at
}

func (t *Timeline) open(kind activity.Kind, at time.Time) int {
	t.nextID++
	t.Activities = append(t.Activities, activity.Activity{ID: t.nextID, Kind: kind, Started: at, Updated: at})
	return len(t.Activities) - 1
}

func (t *Timeline) last() *activity.Activity {
	if len(t.Activities) == 0 {
		return nil
	}
	return &t.Activities[len(t.Activities)-1]
}
