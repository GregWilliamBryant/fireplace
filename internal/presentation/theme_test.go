package presentation

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/muesli/termenv"
)

func TestThemeFallsBackToBuiltinWhenFileMissingOrBroken(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "none.json"), bad} {
		if got := loadTheme(path); got["accent"] != "#f5a742" || len(got) != len(cozyRoles) {
			t.Errorf("%s: theme %v", path, got)
		}
	}
}

func TestThemeReadsRolesFromPaletteFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "palette.json")
	file := `{"vesper":{"roles":{"accent":"sky","error":"nope"},"colors":{"accents":{"sky":{"hex":"#010203"},"nope":{"hex":"bad"}}}}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadTheme(path)
	if got["accent"] != "#010203" || got["error"] != "#e06c75" {
		t.Fatalf("accent %s error %s", got["accent"], got["error"])
	}
}

func TestBoxColoursStayDistinctInThe256ColourFallback(t *testing.T) {
	seen := map[string]bool{}
	for _, sk := range boxSkins {
		c := termenv.ANSI256.Color(string(sk.bg256)).Sequence(true)
		if seen[c] {
			t.Errorf("%s collapses onto another box colour in 256 colours", sk.bg256)
		}
		seen[c] = true
	}
}
