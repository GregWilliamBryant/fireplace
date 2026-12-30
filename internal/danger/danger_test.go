package danger

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func entries(t *testing.T, s Store) []Entry {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.Dir, "index.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var all []Entry
	for _, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			t.Fatalf("damaged line %q: %v", line, err)
		}
		all = append(all, e)
	}
	return all
}

func detail(t *testing.T, s Store, e Entry) (Detail, int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.Dir, e.Detail))
	if err != nil {
		t.Fatal(err)
	}
	var d Detail
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	return d, len(data)
}

func TestRecordLinksOwnerOnlyIndexAndDetail(t *testing.T) {
	s := Store{Dir: filepath.Join(t.TempDir(), "dangers")}
	input := `{"command":"TOKEN=hunter2 rm -rf /srv/data"}`
	err := s.Record(Danger{
		Session: "../../escape", Tool: "Bash", Rule: "recursive-delete",
		Subject: "TOKEN=hunter2 rm -rf /srv/data", Input: input, Message: "no deleting",
	})
	if err != nil {
		t.Fatal(err)
	}
	e := entries(t, s)[0]
	if e.Summary != "Bash refused by recursive-delete: rm" {
		t.Errorf("summary %q", e.Summary)
	}
	if d, _ := detail(t, s, e); d.ID != e.ID || d.Input != input || d.Message != "no deleting" || d.Truncated {
		t.Errorf("detail %+v", d)
	}
	if !strings.HasPrefix(e.Detail, filepath.Join("sessions", "______escape")) {
		t.Errorf("detail path %q", e.Detail)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for path, want := range map[string]os.FileMode{
		".": 0o700, "sessions": 0o700, filepath.Dir(e.Detail): 0o700,
		"index.jsonl": 0o600, e.Detail: 0o600,
	} {
		info, err := os.Stat(filepath.Join(s.Dir, path))
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %v", path, info.Mode().Perm(), err, want)
		}
	}
}

func TestOversizedDetailIsTruncated(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	if err := s.Record(Danger{Input: strings.Repeat("é\n<", maxDetail), Message: "kept"}); err != nil {
		t.Fatal(err)
	}
	d, size := detail(t, s, entries(t, s)[0])
	if !d.Truncated || size > maxDetail || d.Message != "kept" || d.Input == "" || !utf8.ValidString(d.Input) {
		t.Errorf("truncated %v, size %d, message %q", d.Truncated, size, d.Message)
	}
}

func TestConcurrentWritersKeepLinesIntact(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := s.Record(Danger{Session: "s", Project: strings.Repeat("p", 2000)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if n := len(entries(t, s)); n != 50 {
		t.Errorf("%d entries, want 50", n)
	}
}

func TestCheckedAppendsALinePerCall(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	for range 2 {
		if err := store.Checked(Check{Project: "p", Session: "s", Mode: "attended"}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(store.Dir, "sessions", "s", "checks.jsonl")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), `"session":"s"`); n != 2 {
		t.Errorf("%d checks: %s", n, data)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(store.Dir, "index.jsonl")); err == nil {
		t.Error("a check is not a danger")
	}
}
