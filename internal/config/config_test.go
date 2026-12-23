package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestPRsDefaultsOverlayAndValidation(t *testing.T) {
	repo, sub := isolate(t)
	local := filepath.Join(repo, ".local/tools/"+toolName+"/config-local.json")
	c, err := Load(sub)
	if err != nil || c.PRs.Validate() != nil || *c.PRs.MaxOpen != 3 || c.PRs.Hold.End != "17:30" || c.PRs.Size.Limit() != 220 {
		t.Fatalf("defaults: %+v, %v", c.PRs, err)
	}
	shared, _ := sharedPath()
	write(t, shared, `{"prs":{"maxOpen":5,"size":{"max":300}}}`)
	write(t, local, `{"prs":{"hold":{"start":"08:00"},"size":{"target":50}}}`)
	c, err = Load(sub)
	if err != nil || c.PRs.Validate() != nil || *c.PRs.MaxOpen != 5 || c.PRs.Size.Max != 300 ||
		c.PRs.Size.Target != 50 || c.PRs.Hold.Start != "08:00" || c.PRs.Hold.End != "17:30" {
		t.Fatalf("overlay: %+v, %v", c.PRs, err)
	}
	write(t, local, `{"prs":{"hold":null,"maxOpen":null}}`)
	if c, err = Load(sub); err != nil || c.PRs.Hold != nil || c.PRs.MaxOpen != nil || c.PRs.Validate() != nil {
		t.Fatalf("disabled: %+v, %v", c.PRs, err)
	}
	for body, want := range map[string]string{
		`{"prs":{"size":{"max":-1}}}`:          "prs.size.max",
		`{"prs":{"size":{"tolerance":-5}}}`:    "prs.size.tolerance",
		`{"prs":{"hold":{"start":"18:00"}}}`:   "prs.hold",
		`{"prs":{"hold":{"days":["funday"]}}}`: "prs.hold.days",
		`{"prs":{"maxOpen":0}}`:                "prs.maxOpen",
		`{"prs":{"size":{"target":500}}}`:      "prs.size.target",
		`{"prs":{"hold":{"start":"9am"}}}`:     "prs.hold.start",
		`{"prs":{"review":{"maxParts":1}}}`:    "prs.review.maxParts",
		`{"prs":{"review":{"maxFix":0}}}`:      "prs.review.maxFix",
		`{"prs":{"review":{"maxRework":0}}}`:   "prs.review.maxRework",
		`{"prs":{"review":{"stall":1}}}`:       "prs.review.stall",
		`{"prs":{"review":{"bogus":1}}}`:       "bogus",
	} {
		write(t, local, body)
		c, err := Load(sub)
		if err == nil {
			err = c.PRs.Validate()
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want mention of %s", body, err, want)
		}
	}
	write(t, local, `{"prs":{"review":{"enabled":false,"maxParts":2}}}`)
	if c, err = Load(sub); err != nil || c.PRs.Review.Enabled || c.PRs.Review.MaxParts != 2 || c.PRs.Review.MaxFix != 2 || c.PRs.Validate() != nil {
		t.Fatalf("review overlay: %+v, %v", c.PRs.Review, err)
	}
	write(t, local, `{"prs":{"bogus":1}}`)
	if _, err := Load(sub); err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Errorf("unknown key: %v", err)
	}
}

func TestHoldActive(t *testing.T) {
	h := DefaultPRs().Hold
	at := func(s string) time.Time { v, _ := time.ParseInLocation("2006-01-02 15:04", s, time.UTC); return v }
	if end, on := h.Active(at("2026-12-23 10:00")); !on || end != at("2026-12-23 17:30") {
		t.Errorf("inside: %v %v", end, on)
	}
	for _, s := range []string{"2026-12-23 08:59", "2026-12-23 17:30"} {
		if _, on := h.Active(at(s)); on {
			t.Errorf("%s should be outside", s)
		}
	}
	weekdaysOnly := Hold{Start: "09:00", End: "17:00", Days: []string{"mon", "tue", "wed", "thu", "fri"}}
	if _, on := weekdaysOnly.Active(at("2026-12-26 10:00")); on { // Saturday
		t.Error("Saturday should not hold")
	}
}
