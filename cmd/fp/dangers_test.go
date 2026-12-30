package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/loop"
)

func TestDangerRecorderPlacesTheDenialInTheLoop(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	t.Setenv(loopEnv, "") // restored after dangerRecorder sets it
	spec := loop.Spec{Root: root, Name: "demo"}
	path := filepath.Join(root, filepath.FromSlash(spec.Path()))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	record := dangerRecorder(spec, `{"iteration":3}`)
	// The task is the one underway when the call is denied.
	if err := os.WriteFile(path, []byte("**State:** In Progress\n## Tasks\n- [P] T2 x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := record.Record(danger.Danger{Session: "s"}); err != nil {
		t.Fatal(err)
	}
	store, err := danger.Default()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(store.Dir, "index.jsonl"))
	if err != nil || !strings.Contains(string(data), `"spec":"demo","iteration":3,"task":"T2"`) {
		t.Errorf("%s %v", data, err)
	}
	if err := hooked.Record(danger.Danger{Project: root, Session: "s", Mode: "unattended"}); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(store.Dir, "index.jsonl"))
	if err != nil || strings.Count(string(data), `"spec":"demo","iteration":3,"task":"T2"`) != 2 {
		t.Errorf("%s %v", data, err)
	}
}
