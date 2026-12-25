package prs

import (
	"reflect"
	"testing"
	"time"
)

func stackFile() File {
	t0 := time.Unix(1000, 0)
	mk := func(b, base string, n int) Entry {
		return Entry{Branch: b, Base: base, Queued: t0.Add(time.Duration(n) * time.Minute)}
	}
	return File{Entries: []Entry{mk("a", "main", 0), mk("b", "a", 1), mk("c", "b", 2), mk("x", "main", 3)}}
}

func names(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Branch)
	}
	return out
}

func TestStackOrderAndFurthest(t *testing.T) {
	f := stackFile()
	if got := names(f.Stack(nil)); !reflect.DeepEqual(got, []string{"a", "b", "c", "x"}) {
		t.Fatalf("stack = %v", got)
	}
	if b, ok := f.Furthest(nil); !ok || b != "x" {
		t.Fatalf("furthest = %q %v", b, ok)
	}
	if got := names(f.Above("a", nil)); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Fatalf("above = %v", got)
	}
}

func TestStackSkipsMerged(t *testing.T) {
	f := stackFile()
	remote := map[string]Remote{"a": {Merged: true}, "x": {Merged: true}}
	if got := names(f.Stack(remote)); !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Fatalf("stack = %v", got)
	}
	if b, _ := f.Furthest(remote); b != "c" {
		t.Fatalf("furthest = %q", b)
	}
	all := map[string]Remote{"a": {Merged: true}, "b": {Merged: true}, "c": {Merged: true}, "x": {Merged: true}}
	if _, ok := f.Furthest(all); ok {
		t.Fatal("expected no unmerged work")
	}
}

func TestStackCycleTerminates(t *testing.T) {
	f := File{Entries: []Entry{{Branch: "a", Base: "b"}, {Branch: "b", Base: "a"}}}
	if got := f.Stack(nil); len(got) != 2 {
		t.Fatalf("stack = %v", names(got))
	}
}
