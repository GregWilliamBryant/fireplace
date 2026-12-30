package compose

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

var origin = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func at(seconds int) time.Time { return origin.Add(time.Duration(seconds) * time.Second) }

func call(id, tool, key, value string) event.ToolCalled {
	input, _ := json.Marshal(map[string]string{key: value})
	return event.ToolCalled{ID: id, Name: tool, Input: input}
}

func ret(id, content string, failed bool) event.ToolReturned {
	return event.ToolReturned{ID: id, Content: content, IsError: failed}
}

func kindsOf(t *Timeline) []activity.Kind {
	var ks []activity.Kind
	for _, a := range t.Activities {
		ks = append(ks, a.Kind)
	}
	return ks
}

func TestConsecutiveReadsAndSearchesShareOneActivity(t *testing.T) {
	tl := New()
	tl.Apply(call("1", "Read", "file_path", "a.go"), at(0))
	tl.Apply(ret("1", "x", false), at(1))
	tl.Apply(call("2", "Read", "file_path", "b.go"), at(2))
	tl.Apply(ret("2", "x", false), at(3))
	tl.Apply(call("3", "Grep", "pattern", "foo"), at(4))
	tl.Apply(ret("3", "x", false), at(5))
	tl.Apply(call("4", "Read", "file_path", "a.go"), at(6))
	tl.Apply(ret("4", "x", false), at(7))

	if len(tl.Activities) != 1 {
		t.Fatalf("want one activity, got %v", kindsOf(tl))
	}
	a := tl.Activities[0]
	if len(a.Calls) != 4 || a.Files() != 2 {
		t.Fatalf("want 4 calls over 2 files, got %d calls %d files", len(a.Calls), a.Files())
	}
}

func TestKindChangeStartsNewActivity(t *testing.T) {
	tl := New()
	tl.Apply(call("1", "Read", "file_path", "a.go"), at(0))
	tl.Apply(ret("1", "x", false), at(1))
	tl.Apply(call("2", "Edit", "file_path", "a.go"), at(2))
	tl.Apply(ret("2", "x", false), at(3))
	tl.Apply(call("3", "Bash", "command", "go test ./..."), at(4))

	want := []activity.Kind{activity.Investigate, activity.Implement, activity.Execute}
	got := kindsOf(tl)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("want %v, got %v", want, got)
		}
	}
	if !tl.Activities[2].Running() || tl.Activities[1].Running() {
		t.Fatal("only the bash activity should be running")
	}
}

func TestGroupFinishesOnlyWhenEveryParallelCallReturns(t *testing.T) {
	tl := New()
	tl.Apply(call("1", "Read", "file_path", "a.go"), at(0))
	tl.Apply(call("2", "Read", "file_path", "b.go"), at(0))
	tl.Apply(ret("1", "x", false), at(1))
	if !tl.Activities[0].Finished.IsZero() {
		t.Fatal("finished while a call was pending")
	}
	tl.Apply(ret("2", "x", false), at(2))
	if !tl.Activities[0].Finished.Equal(at(2)) {
		t.Fatalf("want finished at 2s, got %v", tl.Activities[0].Finished)
	}
}

func TestReopeningAGroupClearsItsFinishTime(t *testing.T) {
	tl := New()
	tl.Apply(call("1", "Read", "file_path", "a.go"), at(0))
	tl.Apply(ret("1", "x", false), at(1))
	tl.Apply(call("2", "Read", "file_path", "b.go"), at(2))
	if !tl.Activities[0].Finished.IsZero() || !tl.Activities[0].Running() {
		t.Fatal("group should be running again")
	}
}

func TestStreamedTextUpdatesOneActivity(t *testing.T) {
	tl := New()
	for _, s := range []string{"Hel", "lo ", "there"} {
		tl.Apply(event.TextDelta{Text: s}, at(0))
	}
	if len(tl.Activities) != 1 || tl.Activities[0].Text != "Hello there" || !tl.Activities[0].Running() {
		t.Fatalf("got %+v", tl.Activities)
	}
	tl.Apply(event.MessageEnded{}, at(1))
	if tl.Activities[0].Running() {
		t.Fatal("message should be closed")
	}
}

func TestBlankMessagesLeaveNoActivity(t *testing.T) {
	tl := New()
	tl.Apply(event.TextDelta{Text: "\n\n"}, at(0))
	tl.Apply(event.MessageEnded{}, at(1))
	if len(tl.Activities) != 0 {
		t.Fatalf("want none, got %v", kindsOf(tl))
	}
}

func TestThinkingThenTextAreSeparateActivities(t *testing.T) {
	tl := New()
	tl.Apply(event.ThinkingDelta{}, at(0))
	tl.Apply(event.ThinkingDelta{}, at(1))
	tl.Apply(event.TextDelta{Text: "ok"}, at(2))
	got := kindsOf(tl)
	if len(got) != 2 || got[0] != activity.Thinking || got[1] != activity.Message {
		t.Fatalf("got %v", got)
	}
	if tl.Activities[0].Running() {
		t.Fatal("thinking should have closed")
	}
}

func TestFailedToolMarksActivityFailing(t *testing.T) {
	tl := New()
	tl.Apply(call("1", "Read", "file_path", "missing.go"), at(0))
	tl.Apply(ret("1", "no such file", true), at(1))
	a := tl.Activities[0]
	if !a.Failing() || a.FirstError() != "no such file" {
		t.Fatalf("got %+v", a)
	}
}

func TestCompletionPinsTheAnswerUntilNextPrompt(t *testing.T) {
	tl := New()
	tl.Submit("hi", at(0))
	tl.Apply(event.TextDelta{Text: "answer"}, at(1))
	tl.Apply(event.MessageEnded{}, at(2))
	tl.Apply(event.Completed{Cost: 0.02, Turns: 1}, at(3))
	if !tl.Activities[1].Pinned || !tl.Activities[2].Pinned {
		t.Fatalf("answer and result should be pinned: %+v", tl.Activities)
	}
	tl.Submit("again", at(4))
	for _, a := range tl.Activities {
		if a.Pinned {
			t.Fatalf("submit should unpin, %+v pinned", a)
		}
	}
}

func TestCostIsCumulativeAndTurnCostIsTheDifference(t *testing.T) {
	tl := New()
	tl.Apply(event.Completed{Cost: 0.05, Turns: 2}, at(0))
	tl.Apply(event.Completed{Cost: 0.07, Turns: 1}, at(1))
	if tl.Session.Cost != 0.07 || tl.Session.Turns != 3 {
		t.Fatalf("got cost %v turns %d", tl.Session.Cost, tl.Session.Turns)
	}
	if got := tl.Activities[1].Outcome.Cost; got < 0.0199 || got > 0.0201 {
		t.Fatalf("want turn cost 0.02, got %v", got)
	}
}

func TestSessionLearnsContextWindowAndCompaction(t *testing.T) {
	tl := New()
	tl.Apply(event.ContextUsed{Tokens: event.Tokens{Input: 10, CacheRead: 90}}, at(0))
	tl.Apply(event.Completed{Window: 1000}, at(1))
	tl.Apply(event.Compacted{Before: 900}, at(2))
	s := tl.Session
	if s.Context != 100 || s.Window != 1000 || s.Compactions != 1 {
		t.Fatalf("got %+v", s)
	}
}

func TestFailureIsPinnedAndClearsState(t *testing.T) {
	tl := New()
	tl.Apply(event.StatusChanged{State: "requesting"}, at(0))
	tl.Apply(event.Failed{Err: errors.New("boom")}, at(1))
	a := tl.Activities[0]
	if !a.Pinned || !a.Failed || a.Text != "boom" || tl.Session.State != "" {
		t.Fatalf("got %+v state %q", a, tl.Session.State)
	}
}
