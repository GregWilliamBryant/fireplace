package prs

import (
	"context"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

func TestWorkingSizeIsAgainstTheNearestQueuedAncestor(t *testing.T) {
	g := repo(t)
	ctx := context.Background()
	size := config.DefaultPRs().Size
	store := NewStore(t.TempDir())
	commit(t, g, "a.txt", 30)
	w, err := g.Working(ctx, store, size)
	if err != nil || w.Branch != "work" || w.Base != "main" || w.Size != 30 {
		t.Fatalf("%+v, %v", w, err)
	}
	if err := store.Update(func(f *File) error { return f.Queue(Entry{Branch: "work", Base: "main"}) }); err != nil {
		t.Fatal(err)
	}
	if _, err := g.run(ctx, "checkout", "-q", "-b", "next"); err != nil {
		t.Fatal(err)
	}
	commit(t, g, "b.txt", 7)
	w, err = g.Working(ctx, store, size)
	if err != nil || w.Base != "work" || w.Size != 7 {
		t.Fatalf("%+v, %v", w, err)
	}
}
