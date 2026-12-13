package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolate(t *testing.T) (repo, sub string) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "cfg"))
	repo = t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	sub = filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	return repo, sub
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMissingConfigUsesDefaultsAndWritesNothing(t *testing.T) {
	repo, sub := isolate(t)
	c, err := Load(sub)
	if err != nil || c.Path != "claude" || !c.Structured() {
		t.Fatalf("got %+v, %v", c, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".local")); err == nil {
		t.Fatal("Load created files")
	}
}

func TestLocalWinsOverSharedAndFindsRepoRoot(t *testing.T) {
	repo, sub := isolate(t)
	shared, _ := sharedPath()
	write(t, shared, `{"path":"/shared/claude","args":["-x"]}`)
	write(t, filepath.Join(repo, ".local/tools/"+toolName+"/config-local.json"), `{"path":"/local/claude"}`)
	c, err := Load(sub)
	if err != nil {
		t.Fatal(err)
	}
	if c.Path != "/local/claude" || len(c.Args) != 1 || c.Args[0] != "-x" {
		t.Fatalf("got %+v", c)
	}
}

func TestDenyRulesAccumulateAcrossFiles(t *testing.T) {
	repo, _ := isolate(t)
	shared, _ := sharedPath()
	write(t, shared, `{"deny":[{"match":"shared"}]}`)
	write(t, filepath.Join(repo, ".local/tools/"+toolName+"/config-local.json"), `{"deny":[{"match":"local"}],"permission_mode":"auto"}`)
	c, err := Load(repo)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Deny) != 2 || c.Deny[0].Match != "shared" || c.Deny[1].Match != "local" || c.PermissionMode != "auto" {
		t.Fatalf("got %+v", c)
	}
}

func TestInvalidJSONNamesFileAndIsNotOverwritten(t *testing.T) {
	repo, _ := isolate(t)
	local := filepath.Join(repo, ".local/tools/"+toolName+"/config-local.json")
	write(t, local, "{nope")
	if _, err := Load(repo); err == nil || !strings.Contains(err.Error(), local) {
		t.Fatalf("error should name %s: %v", local, err)
	}
	if _, err := Save(repo, Default("claude")); err == nil {
		t.Fatal("Save overwrote invalid config")
	}
	if b, _ := os.ReadFile(local); string(b) != "{nope" {
		t.Fatalf("file changed: %q", b)
	}
}

func TestSaveWritesAtomicallyToLocalPath(t *testing.T) {
	repo, sub := isolate(t)
	path, err := Save(sub, Default("/bin/claude"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(repo, ".local/tools/"+toolName+"/config-local.json"); path != want {
		t.Fatalf("got %s want %s", path, want)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("stray files: %v", entries)
	}
	if c, err := Load(sub); err != nil || c.Path != "/bin/claude" {
		t.Fatalf("got %+v, %v", c, err)
	}
}
