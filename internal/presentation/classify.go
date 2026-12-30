package presentation

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

// subjectWidth bounds the subject (path, pattern or command) in a rollup title.
const subjectWidth = 48

// workdir anchors the relative paths shown in rollup titles.
var workdir, _ = os.Getwd()

// classOf names the kind of work a tool call does. It reads only the tool and
// its target, never the model.
func classOf(c activity.Call) verbs {
	if v, ok := toolVerbs[c.Tool]; ok {
		return v
	}
	if c.Tool == "Bash" {
		return verbs{"Running", "Ran"}
	}
	return verbs{"Using " + c.Tool, "Used " + c.Tool}
}

// subjectOf is what a single call acted on: a path relative to the working
// directory, a quoted pattern, a URL or a command.
func subjectOf(c activity.Call) string {
	switch {
	case c.Path != "":
		return relPath(c.Path, workdir, subjectWidth)
	case c.Target == "":
		return ""
	}
	switch c.Tool {
	case "Grep", "Glob":
		return "`" + fit(c.Target, subjectWidth-2) + "`"
	case "Bash":
		return "`" + fit(c.Target, subjectWidth-2) + "`"
	case "WebFetch", "WebSearch", "Task", "Agent":
		return fit(c.Target, subjectWidth)
	}
	return ""
}

// relPath makes p relative to dir when it lies beneath it, then keeps its
// final components so the file name stays visible within width.
func relPath(p, dir string, width int) string {
	if dir != "" && filepath.IsAbs(p) {
		if rel, err := filepath.Rel(dir, p); err == nil && !strings.HasPrefix(rel, "..") {
			p = rel
		}
	}
	if len([]rune(p)) <= width {
		return p
	}
	parts := strings.Split(p, "/")
	out := parts[len(parts)-1]
	for i := len(parts) - 2; i >= 0; i-- {
		next := parts[i] + "/" + out
		if len([]rune(next))+2 > width {
			break
		}
		out = next
	}
	return "…/" + out
}

// classTitle names the work of an activity made of tool calls. One call
// carries its subject; several give their distinct classes.
func classTitle(a activity.Activity, active bool) (string, bool) {
	if len(a.Calls) == 0 || a.Kind == activity.Other {
		return "", false
	}
	pick := func(v verbs) string {
		if active {
			return v.active
		}
		return v.done
	}
	if len(a.Calls) == 1 {
		c := a.Calls[0]
		title := pick(classOf(c))
		if s := subjectOf(c); s != "" {
			title += " " + s
		}
		return title, true
	}
	var names []string
	seen := map[string]bool{}
	for _, c := range a.Calls {
		n := pick(classOf(c))
		if !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	return strings.Join(names, ", "), true
}
