package prs

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestMakeVerifier(t *testing.T) {
	g := repo(t)
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(g.Dir, "Makefile"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("lint build test:\n\t@true\n")
	commit(t, g, "ok.txt", 1)
	good, _ := g.run(context.Background(), "rev-parse", "HEAD")
	write("lint build:\n\t@true\ntest:\n\t@false\n")
	commit(t, g, "bad.txt", 1)
	bad, _ := g.run(context.Background(), "rev-parse", "HEAD")
	v := MakeVerifier(g.Dir)
	if err := v(context.Background(), string(good[:40])); err != nil {
		t.Fatalf("good: %v", err)
	}
	if err := v(context.Background(), string(bad[:40])); err == nil {
		t.Fatal("bad revision should fail")
	}
}
