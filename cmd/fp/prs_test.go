package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/prs"
)

func TestQueueRecordsTheBranchWithoutRaising(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "r"}, {"checkout", "-q", "-b", "pr/01-x-y"}} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	var out bytes.Buffer
	if err := queueBranch(&out, dir, queueRequest{Title: "[PR 01] x: y", Spec: "x", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	f, err := prs.NewStore(dir).Load()
	if err != nil || len(f.Entries) != 1 || f.Entries[0].Branch != "pr/01-x-y" || f.Entries[0].Base != "main" || !f.Entries[0].Raised.IsZero() {
		t.Fatalf("%+v, %v", f, err)
	}
	if !strings.Contains(out.String(), "queued pr/01-x-y") {
		t.Errorf("output %q", out.String())
	}
	if queueBranch(&out, dir, queueRequest{Spec: "x"}) == nil {
		t.Error("a title is required")
	}
	if queueBranch(&out, dir, queueRequest{Title: "t", Spec: "x", Branch: "main", Base: "x"}) == nil {
		t.Error("a protected branch was queued")
	}
	_ = os.Remove(filepath.Join(dir, "x"))
}
