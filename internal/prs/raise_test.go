package prs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

type fakeHost struct {
	open    int
	remote  map[string]Remote
	remErr  error
	created []Entry
	calls   int
	failNew error
	lag     bool // a new pull request is not yet counted as open
}

func (h *fakeHost) OpenCount(context.Context) (int, error) { h.calls++; return h.open, nil }
func (h *fakeHost) Remotes(context.Context) (map[string]Remote, error) {
	h.calls++
	return h.remote, h.remErr
}
func (h *fakeHost) Create(_ context.Context, e Entry) (int, error) {
	h.calls++
	if h.failNew != nil {
		return 0, h.failNew
	}
	h.created = append(h.created, e)
	if !h.lag {
		h.open++
	}
	return 100 + len(h.created), nil
}

type fakeRepo struct {
	sizes  map[string]int
	bases  map[string]Base
	pushed []string
	split  func(Entry) (Split, error)
}

func (r *fakeRepo) Size(_ context.Context, _, to string, _ []string) (int, error) {
	return r.sizes[to], nil
}
func (r *fakeRepo) Base(_ context.Context, b string) (Base, string, error) {
	return r.bases[b], "main", nil
}
func (r *fakeRepo) Push(_ context.Context, b string) error {
	r.pushed = append(r.pushed, b)
	return nil
}
func (r *fakeRepo) SplitEntry(_ context.Context, e Entry, _ config.Size, _ Verifier) (Split, error) {
	return r.split(e)
}

func setup(t *testing.T, h *fakeHost, repo *fakeRepo, entries ...Entry) (*Raiser, Store) {
	t.Helper()
	st := NewStore(t.TempDir())
	if err := st.Update(func(f *File) error { f.Entries = entries; return nil }); err != nil {
		t.Fatal(err)
	}
	cfg := config.DefaultPRs()
	now := at("2026-12-23 20:00")
	return &Raiser{
		Store: st, Host: h, Repo: repo, Size: cfg.Size, Now: now,
		Eval: &Evaluator{Config: cfg, Now: now, Open: h},
	}, st
}

func ent(branch, base string) Entry {
	return Entry{Branch: branch, Base: base, Title: branch, Queued: time.Unix(1, 0)}
}

func TestRaiseInStackOrderReevaluatingAfterEach(t *testing.T) {
	h := &fakeHost{open: 1}
	repo := &fakeRepo{sizes: map[string]int{"a": 10, "b": 10, "c": 10, "d": 10}}
	// Listed out of order: b is based on a, so a goes first despite file order.
	r, st := setup(t, h, repo, ent("b", "a"), ent("a", "main"), ent("c", "b"), ent("d", "c"))
	res, err := r.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Limit 3 with 1 open: two raised, then waiting for slot.
	if len(res.Raised) != 2 || res.Raised[0].Branch != "a" || res.Raised[1].Branch != "b" {
		t.Fatalf("raised %+v", res.Raised)
	}
	f, _ := st.Load()
	c := f.Entries[f.Find("c")]
	if c.State != StateWaitingSlot || c.Reason == "" || !c.Raised.IsZero() {
		t.Fatalf("c = %+v", c)
	}
	if len(repo.pushed) != 2 {
		t.Fatalf("pushed %v", repo.pushed)
	}
}

func TestRaiseOnceAcrossRuns(t *testing.T) {
	h := &fakeHost{}
	repo := &fakeRepo{sizes: map[string]int{"a": 10}}
	r, _ := setup(t, h, repo, ent("a", "main"))
	for range 2 {
		if _, err := r.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.created) != 1 {
		t.Fatalf("created %d", len(h.created))
	}
}

func TestEmptyQueueMakesNoRequest(t *testing.T) {
	h := &fakeHost{}
	r, _ := setup(t, h, &fakeRepo{})
	if _, err := r.Run(context.Background()); err != nil || h.calls != 0 {
		t.Fatalf("err=%v calls=%d", err, h.calls)
	}
}

func TestGitHubAuthoritative(t *testing.T) {
	h := &fakeHost{remote: map[string]Remote{"a": {Number: 7, Open: true}}}
	r, st := setup(t, h, &fakeRepo{sizes: map[string]int{"a": 10}}, ent("a", "main"))
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f, _ := st.Load()
	if len(h.created) != 0 || f.Entries[0].Number != 7 || f.Entries[0].Raised.IsZero() {
		t.Fatalf("%+v created=%d", f.Entries[0], len(h.created))
	}
}

func TestRemotesUnavailableKeepsQueuedReportsOnce(t *testing.T) {
	h := &fakeHost{remErr: errors.New("gh: not logged in")}
	r, st := setup(t, h, &fakeRepo{}, ent("a", "main"))
	res, _ := r.Run(context.Background())
	res2, _ := r.Run(context.Background())
	f, _ := st.Load()
	if len(res.Causes) != 1 || len(res2.Causes) != 0 || f.Entries[0].State != StateQueued || len(h.created) != 0 {
		t.Fatalf("%+v %+v %+v", res, res2, f.Entries[0])
	}
}

func TestOversizedSplitsThenRaisesInOrder(t *testing.T) {
	h := &fakeHost{}
	repo := &fakeRepo{sizes: map[string]int{"big": 500, "big-part1": 250, "main": 0}}
	repo.split = func(e Entry) (Split, error) {
		a, b := e, e
		a.Branch, a.Title = "big-part1", "t (1/2)"
		b.Base, b.Title = "big-part1", "t (2/2)"
		return Split{First: a, Second: b}, nil
	}
	r, _ := setup(t, h, repo, ent("big", "main"))
	res, err := r.Run(context.Background())
	if err != nil || len(res.Split) != 1 || len(res.Raised) != 2 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if res.Raised[0].Branch != "big-part1" || res.Raised[1].Branch != "big" || res.Raised[1].Base != "big-part1" {
		t.Fatalf("%+v", res.Raised)
	}
}

func TestOversizedUnsplittableNeedsEngineer(t *testing.T) {
	for name, err := range map[string]error{
		"cannot": ErrCannotSplit{Why: "nothing passes"},
		"model":  ErrNeedsModel,
	} {
		t.Run(name, func(t *testing.T) {
			h := &fakeHost{}
			repo := &fakeRepo{sizes: map[string]int{"big": 500}}
			repo.split = func(Entry) (Split, error) { return Split{}, err }
			r, st := setup(t, h, repo, ent("big", "main"), ent("next", "big"))
			res, _ := r.Run(context.Background())
			f, _ := st.Load()
			if len(h.created) != 0 || f.Entries[0].State != StateNeedsEngineer || f.Entries[0].Reason == "" {
				t.Fatalf("%+v", f.Entries[0])
			}
			if (name == "model") != (len(res.Requests) == 1) {
				t.Fatalf("requests %v", res.Requests)
			}
			if f.Entries[1].Reason != "waiting for base big" {
				t.Fatalf("dependent %+v", f.Entries[1])
			}
		})
	}
}

func TestHeldMarksEntries(t *testing.T) {
	h := &fakeHost{}
	r, st := setup(t, h, &fakeRepo{sizes: map[string]int{"a": 1}}, ent("a", "main"))
	r.Eval.Now = at("2026-12-23 12:00")
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f, _ := st.Load()
	if f.Entries[0].State != StateHeld || len(h.created) != 0 {
		t.Fatalf("%+v", f.Entries[0])
	}
}

func TestFailedCreateKeepsItsCause(t *testing.T) {
	h := &fakeHost{failNew: errors.New("gh pr create: exit status 1: GraphQL: base\nbranch is invalid")}
	r, st := setup(t, h, &fakeRepo{sizes: map[string]int{"a": 10}}, ent("a", "main"))
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f, _ := st.Load()
	got := f.Entries[f.Find("a")].Reason
	if want := "pull request not created: gh pr create: exit status 1: GraphQL: base branch is invalid"; got != want {
		t.Fatalf("reason %q, want %q", got, want)
	}
}

func TestMergedBaseIsRetargetedToWhereItWasMerged(t *testing.T) {
	h := &fakeHost{remote: map[string]Remote{"a": {Number: 1, Merged: true}, "b": {Number: 2, Merged: true}}}
	repo := &fakeRepo{sizes: map[string]int{"c": 10}}
	// a was merged into main, b (based on a) into a's place, and c is based on b.
	a, b, c := ent("a", "main"), ent("b", "a"), ent("c", "b")
	r, st := setup(t, h, repo, a, b, c)
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.created) != 1 || h.created[0].Branch != "c" || h.created[0].Base != "main" {
		t.Fatalf("created %+v", h.created)
	}
	f, _ := st.Load()
	if got := f.Entries[f.Find("c")].Base; got != "main" {
		t.Fatalf("base %q", got)
	}
}

func TestOpenLimitHoldsWhenGitHubLags(t *testing.T) {
	h := &fakeHost{lag: true}
	repo := &fakeRepo{sizes: map[string]int{"a": 1, "b": 1, "c": 1, "d": 1, "e": 1}}
	r, _ := setup(t, h, repo, ent("a", "main"), ent("b", "a"), ent("c", "b"), ent("d", "c"), ent("e", "d"))
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.created) != 3 {
		t.Fatalf("raised %d with a limit of 3", len(h.created))
	}
}

func TestBaseGoneAndMergedMovesToDefaultBranch(t *testing.T) {
	h := &fakeHost{}
	repo := &fakeRepo{sizes: map[string]int{"c": 1}, bases: map[string]Base{"gone": BaseMerged}}
	r, st := setup(t, h, repo, ent("c", "gone"))
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.created) != 1 || h.created[0].Base != "main" {
		t.Fatalf("created %+v", h.created)
	}
	if f, _ := st.Load(); f.Entries[0].Base != "main" {
		t.Fatalf("base %q", f.Entries[0].Base)
	}
}

func TestBaseGoneAndNotMergedNeedsAnEngineer(t *testing.T) {
	h := &fakeHost{}
	repo := &fakeRepo{sizes: map[string]int{"c": 1}, bases: map[string]Base{"gone": BaseLost}}
	r, st := setup(t, h, repo, ent("c", "gone"))
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	f, _ := st.Load()
	if len(h.created) != 0 || f.Entries[0].State != StateNeedsEngineer || !strings.Contains(f.Entries[0].Reason, "gone from origin") {
		t.Fatalf("created %d, entry %+v", len(h.created), f.Entries[0])
	}
}

func TestEntryGivesUpAfterRepeatedFailuresAndRetriesWhenAsked(t *testing.T) {
	h := &fakeHost{failNew: errors.New("boom")}
	r, st := setup(t, h, &fakeRepo{sizes: map[string]int{"a": 1}}, ent("a", "main"))
	for range MaxFailures + 2 {
		if _, err := r.Run(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	f, _ := st.Load()
	if e := f.Entries[0]; e.State != StateNeedsEngineer || e.Failures != MaxFailures || !strings.Contains(e.Reason, "boom") {
		t.Fatalf("entry %+v", e)
	}
	h.failNew, r.Retry = nil, true
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f, _ := st.Load(); f.Entries[0].Raised.IsZero() || f.Entries[0].Failures != 0 {
		t.Fatalf("entry %+v", f.Entries[0])
	}
}

func TestWholeStackMergedAndDeleted(t *testing.T) {
	// a, b, c were raised and merged in order and their branches deleted; d and e
	// are queued on them and must be raised against main.
	remote := map[string]Remote{"a": {Number: 1, Merged: true}, "b": {Number: 2, Merged: true}, "c": {Number: 3, Merged: true}}
	h := &fakeHost{remote: remote}
	repo := &fakeRepo{sizes: map[string]int{"d": 1, "e": 1}, bases: map[string]Base{"c": BaseMerged}}
	raised := time.Unix(5, 0)
	a, b, c := ent("a", "main"), ent("b", "a"), ent("c", "b")
	a.Raised, a.Number, b.Raised, b.Number, c.Raised, c.Number = raised, 1, raised, 2, raised, 3
	r, st := setup(t, h, repo, a, b, c, ent("d", "c"), ent("e", "d"))
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(h.created) != 2 || h.created[0].Base != "main" || h.created[1].Base != "d" {
		t.Fatalf("created %+v", h.created)
	}
	if f, _ := st.Load(); f.Entries[f.Find("e")].Number == 0 {
		t.Fatalf("e not raised")
	}
}

func TestTakeEvaluatesWhileASlotIsFree(t *testing.T) {
	h := &fakeHost{open: 1}
	r, st := setup(t, h, &fakeRepo{sizes: map[string]int{"a": 10}}, ent("a", "main"))
	res, err := r.Take(context.Background())
	if err != nil || len(res.Raised) != 1 {
		t.Fatalf("%+v, %v", res, err)
	}
	if f, _ := st.Load(); f.Evaluated.IsZero() {
		t.Error("the evaluation time was not recorded")
	}
}

func TestTakeAtTheLimitWaitsAnHour(t *testing.T) {
	h := &fakeHost{open: 3}
	r, _ := setup(t, h, &fakeRepo{sizes: map[string]int{"a": 10}}, ent("a", "main"))
	ctx := context.Background()
	if _, err := r.Take(ctx); err != nil { // never evaluated: evaluates
		t.Fatal(err)
	}
	h.calls = 0
	if _, err := r.Take(ctx); err != nil || h.calls != 1 { // only the open count is read
		t.Fatalf("calls %d, %v", h.calls, err)
	}
	h.open = 2 // a slot frees: evaluated at once, however recent the last
	if res, err := r.Take(ctx); err != nil || len(res.Raised) != 1 {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestTakeAtTheLimitEvaluatesAfterAnHour(t *testing.T) {
	h := &fakeHost{open: 3}
	r, st := setup(t, h, &fakeRepo{}, ent("a", "main"))
	_ = st.Update(func(f *File) error { f.Evaluated = r.Now().Add(-time.Hour); return nil })
	h.calls = 0
	if _, err := r.Take(context.Background()); err != nil || h.calls < 2 {
		t.Fatalf("calls %d, %v", h.calls, err)
	}
}
