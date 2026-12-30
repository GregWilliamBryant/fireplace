package presentation

import (
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

type verbs struct{ active, done string }

var toolVerbs = map[string]verbs{
	"Read":         {"Reading", "Read"},
	"Grep":         {"Searching", "Searched"},
	"Glob":         {"Searching", "Searched"},
	"WebFetch":     {"Fetching", "Fetched"},
	"WebSearch":    {"Searching web", "Searched web"},
	"Edit":         {"Editing", "Edited"},
	"Write":        {"Writing", "Wrote"},
	"NotebookEdit": {"Editing notebook", "Edited notebook"},
	"Task":         {"Delegating", "Delegated"},
	"Agent":        {"Delegating", "Delegated"},
}

var kindVerbs = map[activity.Kind]verbs{
	activity.Investigate: {"Investigating", "Investigated"},
	activity.Implement:   {"Implementing", "Implemented"},
	activity.Delegate:    {"Delegating", "Delegated"},
	activity.Thinking:    {"Thinking", "Thought"},
	activity.Message:     {"Responding", "Response"},
	activity.Result:      {"Done", "Done"},
}

func titleOf(a activity.Activity, active bool) string {
	switch a.Kind {
	case activity.Investigate, activity.Implement, activity.Execute, activity.Delegate:
		if t, ok := classTitle(a, active); ok {
			return t
		}
	}
	v := verbsOf(a)
	if active {
		return v.active
	}
	return v.done
}

func verbsOf(a activity.Activity) verbs {
	tools := a.Tools()
	switch {
	case a.Kind == activity.Result && a.Failed:
		return verbs{"Failed", "Failed"}
	case a.Kind == activity.Execute:
		if len(a.Calls) > 1 {
			return verbs{"Running commands", "Ran commands"}
		}
		return verbs{"Running command", "Ran command"}
	case len(tools) == 1 && toolVerbs[tools[0]] != verbs{}:
		return toolVerbs[tools[0]]
	case a.Kind == activity.Other:
		names := strings.Join(tools, " · ")
		return verbs{"Using " + names, "Used " + names}
	}
	return kindVerbs[a.Kind]
}
