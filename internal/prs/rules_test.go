package prs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

type fakeOpen struct {
	n     int
	err   error
	calls int
}

func (f *fakeOpen) OpenCount(context.Context) (int, error) { f.calls++; return f.n, f.err }

func at(s string) func() time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", s, time.Local)
	return func() time.Time { return t }
}

func TestEvaluate(t *testing.T) {
	ctx := context.Background()
	t.Run("empty queue makes no request", func(t *testing.T) {
		f := &fakeOpen{}
		e := &Evaluator{Config: config.DefaultPRs(), Now: at("2026-12-23 12:00"), Open: f}
		if v := e.Evaluate(ctx, 0); v.Allowed || f.calls != 0 {
			t.Fatalf("v=%+v calls=%d", v, f.calls)
		}
	})
	t.Run("hold wins before open limit", func(t *testing.T) {
		f := &fakeOpen{n: 9}
		e := &Evaluator{Config: config.DefaultPRs(), Now: at("2026-12-23 12:00"), Open: f}
		v := e.Evaluate(ctx, 1)
		if v.Allowed || v.State != StateHeld || v.Reason != "held until 17:30" || f.calls != 0 {
			t.Fatalf("v=%+v calls=%d", v, f.calls)
		}
	})
	t.Run("outside window under limit allows", func(t *testing.T) {
		f := &fakeOpen{n: 2}
		e := &Evaluator{Config: config.DefaultPRs(), Now: at("2026-12-23 18:00"), Open: f}
		if v := e.Evaluate(ctx, 1); !v.Allowed {
			t.Fatalf("%+v", v)
		}
	})
	t.Run("at limit waits for slot", func(t *testing.T) {
		e := &Evaluator{Config: config.DefaultPRs(), Now: at("2026-12-23 18:00"), Open: &fakeOpen{n: 3}}
		if v := e.Evaluate(ctx, 1); v.Allowed || v.State != StateWaitingSlot {
			t.Fatalf("%+v", v)
		}
	})
	t.Run("disabled rules are not evaluated", func(t *testing.T) {
		f := &fakeOpen{n: 99}
		e := &Evaluator{Config: config.PRs{}, Now: at("2026-12-23 12:00"), Open: f}
		if v := e.Evaluate(ctx, 1); !v.Allowed || f.calls != 0 {
			t.Fatalf("v=%+v calls=%d", v, f.calls)
		}
	})
	t.Run("undeterminable input stays queued and reports once", func(t *testing.T) {
		e := &Evaluator{Config: config.DefaultPRs(), Now: at("2026-12-23 18:00"), Open: &fakeOpen{err: errors.New("not logged in")}}
		v := e.Evaluate(ctx, 1)
		if v.Allowed || v.State != StateQueued || v.Cause != "not logged in" {
			t.Fatalf("%+v", v)
		}
		if v := e.Evaluate(ctx, 1); v.Allowed || v.Cause != "" {
			t.Fatalf("second %+v", v)
		}
	})
}

func TestGHOpenCount(t *testing.T) {
	ctx := context.Background()
	ok := GH{Run: func(context.Context, ...string) ([]byte, error) { return []byte(`[{"number":1},{"number":2}]`), nil }}
	if n, err := ok.OpenCount(ctx); err != nil || n != 2 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	bad := GH{Run: func(context.Context, ...string) ([]byte, error) { return []byte(`nope`), nil }}
	if _, err := bad.OpenCount(ctx); err == nil {
		t.Fatal("want error for unreadable output")
	}
	down := GH{Run: func(context.Context, ...string) ([]byte, error) { return nil, errors.New("exec: gh: not found") }}
	if _, err := down.OpenCount(ctx); err == nil {
		t.Fatal("want error when gh unavailable")
	}
}
