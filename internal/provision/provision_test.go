package provision

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRerunningKeepsTheLocalConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	first, second := filepath.Join(dir, "claude-a.exe"), filepath.Join(dir, "claude-b.exe")
	for _, path := range []string{first, second} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, location, wrote, err := WorkingFolder(dir, first)
	if err != nil || !wrote {
		t.Fatal(wrote, err)
	}
	edited := `{"path": "/kept/claude", "deny": [{"match": "x"}]}`
	if err := os.WriteFile(location, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, _, wrote, err := WorkingFolder(dir, "")
	if data, _ := os.ReadFile(location); err != nil || wrote || string(data) != edited || cfg.Path != "/kept/claude" {
		t.Fatalf("changed without being asked: %v %v %q %q", err, wrote, data, cfg.Path)
	}

	cfg, _, wrote, err = WorkingFolder(dir, second)
	if err != nil || !wrote || cfg.Path != second || len(cfg.Deny) != 1 {
		t.Fatalf("path not updated alone: %v %v %+v", err, wrote, cfg)
	}
}
