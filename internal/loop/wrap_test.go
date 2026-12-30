package loop_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

// branchEnv is a branch the wrap-up tests drive by hand.
type branchEnv struct {
	size, tip  int // lines on the branch; a counter that stands for its commits
	queued     bool
	verifyErr  error
	delivered  []loop.Handoff
	deliverErr error
	advanced   int
	kinds      []loop.Kind
	details    []string
	notes      []string
	spec       string
}

type step func(e *branchEnv, r loop.Request) string

func word(outcome, summary string) string {
	return `{"schema_version":1,"outcome":"` + outcome + `","markers":[],"summary":"` + summary + `"}`
}

func work(lines int) step {
	return func(e *branchEnv, _ loop.Request) string {
		e.size += lines
		e.tip++
		return word("progress", "did work")
	}
}

func idle() step { return func(*branchEnv, loop.Request) string { return word("progress", "nothing") } }

func reply(js string) step { return func(*branchEnv, loop.Request) string { return js } }

func finish(lines int) step {
	return func(e *branchEnv, _ loop.Request) string {
		e.size += lines
		e.tip++
		if err := os.WriteFile(e.spec, []byte("# Spec\n\n**State:** Complete\n"), 0o600); err != nil {
			panic(err)
		}
		return word("complete", "done")
	}
}

func wrapped(t *testing.T, limit int, steps ...step) (*branchEnv, loop.Engine, *int) {
	t.Helper()
	root := t.TempDir()
	path := filepath.Join(root, ".local", "specs", "demo", "spec.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Spec\n\n**State:** In progress\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := loop.Find(root, "demo")
	if err != nil {
		t.Fatal(err)
	}
	env := &branchEnv{spec: path}
	n := 0
	return env, loop.Engine{
		Spec: spec, Limit: limit,
		Agent: loop.AgentFunc(func(_ context.Context, turn string) (json.RawMessage, error) {
			var r loop.Request
			if err := json.Unmarshal([]byte(turn), &r); err != nil {
				return nil, err
			}
			env.kinds, env.details = append(env.kinds, r.Kind), append(env.details, r.Detail)
			if n >= len(steps) {
				return nil, errors.New("the script ran out")
			}
			n++
			return json.RawMessage(steps[n-1](env, r)), nil
		}),
		Branch: func(context.Context) *loop.Branch {
			return &loop.Branch{Base: "main", Size: env.size, Target: 100, Max: 200, Limit: 220, Queued: env.queued}
		},
		Wrap: &loop.Wrap{
			Verify: func(context.Context) error { return env.verifyErr },
			Deliver: func(_ context.Context, h loop.Handoff) error {
				if env.deliverErr != nil {
					return env.deliverErr
				}
				env.delivered, env.queued = append(env.delivered, h), true
				return nil
			},
			Advance: func(context.Context) (string, error) {
				if !env.queued {
					return "", nil
				}
				env.advanced++
				env.queued, env.size = false, 0
				return "pr/next", nil
			},
			Fingerprint: func(context.Context) string { return string(rune('a'+env.tip)) + env.spec },
			Noted:       func(m string) { env.notes = append(env.notes, m) },
			MaxFix:      2, MaxRework: 2, MaxParts: 3, Stall: 3,
		},
	}, &n
}

func ok(title string) step {
	return reply(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"reviewed","verdict":"ok","title":"` + title + `"}`)
}

func kindsOf(e *branchEnv) string {
	var out []string
	for _, k := range e.kinds {
		if k == loop.KindWork {
			k = "work"
		}
		out = append(out, string(k))
	}
	return strings.Join(out, ",")
}

func TestFullBranchIsReviewedQueuedAndTheNextOneStarted(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(120), ok("Add the queue"), work(30), finish(10), ok("Finish it"))
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// work (full) → review → queued, next branch → work → work completes the
	// spec with 40 lines unqueued → review → queued.
	if got, want := kindsOf(env), "work,review,work,work,review"; got != want || res.Ending != loop.EndComplete {
		t.Fatalf("kinds %s ending %s (%s), want %s complete", got, res.Ending, res.Detail, want)
	}
	if len(env.delivered) != 2 || env.delivered[0].Title != "Add the queue" || env.delivered[0].Spec != "demo" || env.advanced != 1 {
		t.Errorf("delivered %+v advanced %d", env.delivered, env.advanced)
	}
}

func TestFailingChecksStartFixIterationsUntilTheyPass(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(120), func(e *branchEnv, _ loop.Request) string {
		e.verifyErr, e.tip = nil, e.tip+1
		return word("progress", "fixed")
	}, ok("Add the queue"), finish(1), ok("Rest"))
	env.verifyErr = errors.New("make test: FAIL TestX")
	if _, err := engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := kindsOf(env), "work,fix,review,work,review"; got != want {
		t.Fatalf("kinds %s, want %s", got, want)
	}
	if !strings.Contains(env.details[1], "FAIL TestX") {
		t.Errorf("the fix was not told what failed: %q", env.details[1])
	}
}

func TestChecksThatNeverPassEndTheRunNeedingDirection(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(120), work(1), work(1))
	env.verifyErr = errors.New("make test: FAIL")
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Ending != loop.EndDirection || !strings.Contains(res.Detail, "after 2 fix iterations") || len(env.delivered) != 0 {
		t.Errorf("%s %q delivered %d", res.Ending, res.Detail, len(env.delivered))
	}
}

func TestSplitVerdictDeliversEachPart(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(150),
		reply(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"two units","verdict":"split","parts":[{"title":"Queue","through":"abc"},{"title":"Listing","through":"def"}]}`),
		finish(1), ok("Rest"))
	if _, err := engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(env.delivered) != 2 || env.delivered[0].Verdict != loop.VerdictSplit || len(env.delivered[0].Parts) != 2 || env.delivered[0].Parts[1].Through != "def" {
		t.Errorf("delivered %+v", env.delivered)
	}
}

func TestIncompleteVerdictReworksThenReviewsAgain(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(150),
		reply(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"half","verdict":"incomplete","missing":"the tests for Queue"}`),
		work(10), ok("Queue"), finish(1), ok("Rest"))
	if _, err := engine.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got, want := kindsOf(env), "work,review,rework,review,work,review"; got != want {
		t.Fatalf("kinds %s, want %s", got, want)
	}
	if env.details[2] != "the tests for Queue" {
		t.Errorf("the rework was told %q", env.details[2])
	}
}

func TestBranchStillIncompleteAfterTheReworkLimitEndsTheRun(t *testing.T) {
	inc := reply(`{"schema_version":1,"outcome":"progress","markers":[],"summary":"half","verdict":"incomplete","missing":"x"}`)
	env, engine, _ := wrapped(t, 20, work(150), inc, work(1), inc, work(1), inc, work(1), inc)
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Ending != loop.EndDirection || !strings.Contains(res.Detail, "still incomplete after 2 rework") || len(env.delivered) != 0 {
		t.Errorf("%s %q", res.Ending, res.Detail)
	}
}

func TestIterationsThatChangeNothingEndTheRun(t *testing.T) {
	env, engine, n := wrapped(t, 20, idle(), idle(), idle(), idle())
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Ending != loop.EndDirection || !strings.Contains(res.Detail, "3 iterations in a row changed nothing") || *n != 3 || len(env.kinds) != 3 {
		t.Errorf("%s %q after %d", res.Ending, res.Detail, *n)
	}
}

func TestAnIterationThatChangesSomethingResetsTheStallCount(t *testing.T) {
	_, engine, _ := wrapped(t, 20, idle(), idle(), work(1), idle(), idle(), finish(1), ok("Done"))
	res, err := engine.Run(context.Background())
	if err != nil || res.Ending != loop.EndComplete {
		t.Fatalf("%v %s %q", err, res.Ending, res.Detail)
	}
}

func TestReviewThatChangesTheBranchEndsTheRun(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(150), func(e *branchEnv, _ loop.Request) string {
		e.tip++
		return `{"schema_version":1,"outcome":"progress","markers":[],"summary":"x","verdict":"ok","title":"T"}`
	})
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Ending != loop.EndDirection || !strings.Contains(res.Detail, "a review only reads") || len(env.delivered) != 0 {
		t.Errorf("%s %q", res.Ending, res.Detail)
	}
}

func TestReviewsWithoutAVerdictAreRetriedThenEndTheRun(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(150), idle(), idle(), idle())
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Ending != loop.EndDirection || !strings.Contains(res.Detail, "no verdict") || kindsOf(env) != "work,review,review,review" {
		t.Errorf("%s %q %s", res.Ending, res.Detail, kindsOf(env))
	}
}

func TestDeliveryFailureEndsTheRunWithItsReason(t *testing.T) {
	env, engine, _ := wrapped(t, 10, work(150), ok("T"))
	env.deliverErr = errors.New("part 2 fails the checks")
	res, err := engine.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Ending != loop.EndDirection || !strings.Contains(res.Detail, "part 2 fails the checks") {
		t.Errorf("%s %q", res.Ending, res.Detail)
	}
}

func TestCompleteSpecWithNothingToQueueEndsAtOnce(t *testing.T) {
	env, engine, _ := wrapped(t, 10, finish(0))
	res, err := engine.Run(context.Background())
	if err != nil || res.Ending != loop.EndComplete || kindsOf(env) != "work" {
		t.Fatalf("%v %s %s", err, res.Ending, kindsOf(env))
	}
}
