package usage

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestReaderAsksAtMostOncePerInterval(t *testing.T) {
	now := time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	asked := 0
	var fail error
	r := NewReader(func(context.Context) (Reading, error) {
		asked++
		used := float64(asked)
		return Reading{FiveHour: Window{Used: &used}}, fail
	}, func() time.Time { return now })

	read := func(after time.Duration, wantAsked int) (Reading, error) {
		t.Helper()
		now = now.Add(after)
		got, err := r.Read(context.Background())
		if asked != wantAsked {
			t.Fatalf("after %v: asked %d times, want %d", after, asked, wantAsked)
		}
		return got, err
	}
	first, _ := read(0, 1)
	if !first.At.Equal(now) {
		t.Fatalf("reading dated %v, want %v", first.At, now)
	}
	if again, _ := read(Interval-time.Second, 1); again != first {
		t.Fatalf("got %+v, want the cached reading", again)
	}
	fail = errors.New("offline")
	if got, err := read(time.Second, 2); err == nil || got != (Reading{}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	// A failure counts as a request: it is not retried early.
	if _, err := read(time.Second, 2); err == nil {
		t.Fatal("want the cached error")
	}
	fail = nil
	if _, err := read(Interval, 3); err != nil {
		t.Fatal(err)
	}
	if _, err := read(-time.Hour, 4); err != nil {
		t.Fatal(err)
	}
}
