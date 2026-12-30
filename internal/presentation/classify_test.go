package presentation

import (
	"strings"
	"testing"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

func TestRelPathKeepsFileName(t *testing.T) {
	cases := []struct{ path, dir, want string }{
		{"/w/internal/loop/wrap.go", "/w", "internal/loop/wrap.go"},
		{"/elsewhere/x.go", "/w", "/elsewhere/x.go"},
		{"a/very/long/nested/directory/chain/file.go", "", "…/directory/chain/file.go"},
		{"/w/" + strings.Repeat("d", 60) + "/file.go", "/w", "…/file.go"},
	}
	for _, c := range cases {
		if got := relPath(c.path, c.dir, 26); got != c.want {
			t.Errorf("relPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}

func TestClassTitle(t *testing.T) {
	call := func(tool, target, path string) activity.Call {
		return activity.Call{Tool: tool, Target: target, Path: path}
	}
	cases := []struct {
		name  string
		calls []activity.Call
		kind  activity.Kind
		want  string
	}{
		{"edit", []activity.Call{call("Edit", "a.go", "a.go")}, activity.Implement, "Edited a.go"},
		{"write", []activity.Call{call("Write", "a.go", "a.go")}, activity.Implement, "Wrote a.go"},
		{"grep", []activity.Call{call("Grep", "Queued", "")}, activity.Investigate, "Searched `Queued`"},
		{"fetch", []activity.Call{call("WebFetch", "https://x.dev", "")}, activity.Investigate, "Fetched https://x.dev"},
		{"bash", []activity.Call{call("Bash", "make", "")}, activity.Execute, "Ran `make`"},
		{"delegate", []activity.Call{call("Task", "audit", "")}, activity.Delegate, "Delegated audit"},
		{"many", []activity.Call{call("Read", "a", "a"), call("Grep", "x", ""), call("Read", "b", "b")}, activity.Investigate, "Read, Searched"},
	}
	for _, c := range cases {
		got, _ := classTitle(activity.Activity{Kind: c.kind, Calls: c.calls}, false)
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if _, ok := classTitle(activity.Activity{Kind: activity.Other, Calls: []activity.Call{call("Foo", "", "")}}, false); ok {
		t.Error("unclassified tool should fall through to the tool name")
	}
}
