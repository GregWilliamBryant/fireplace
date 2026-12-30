package compose

import (
	"encoding/json"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/activity"
)

var kinds = map[string]activity.Kind{
	"Read":         activity.Investigate,
	"Grep":         activity.Investigate,
	"Glob":         activity.Investigate,
	"WebFetch":     activity.Investigate,
	"WebSearch":    activity.Investigate,
	"Edit":         activity.Implement,
	"Write":        activity.Implement,
	"NotebookEdit": activity.Implement,
	"Bash":         activity.Execute,
	"Task":         activity.Delegate,
	"Agent":        activity.Delegate,
}

var targetField = map[string]string{
	"Bash":         "command",
	"Read":         "file_path",
	"Edit":         "file_path",
	"Write":        "file_path",
	"NotebookEdit": "notebook_path",
	"Grep":         "pattern",
	"Glob":         "pattern",
	"WebFetch":     "url",
	"WebSearch":    "query",
	"Task":         "description",
	"Agent":        "description",
}

var pathTools = map[string]bool{"Read": true, "Edit": true, "Write": true, "NotebookEdit": true}

func kindOf(tool string) activity.Kind {
	if k, ok := kinds[tool]; ok {
		return k
	}
	return activity.Other
}

func callOf(id, tool string, input json.RawMessage) activity.Call {
	target := targetOf(tool, input)
	call := activity.Call{ID: id, Tool: tool, Target: target, Input: input}
	if pathTools[tool] {
		call.Path = target
	}
	return call
}

func targetOf(tool string, input json.RawMessage) string {
	var fields map[string]any
	if json.Unmarshal(input, &fields) != nil {
		return ""
	}
	if value, ok := fields[targetField[tool]].(string); ok {
		return strings.Join(strings.Fields(value), " ")
	}
	return firstString(fields)
}

func firstString(fields map[string]any) string {
	best := ""
	for key, value := range fields {
		if _, ok := value.(string); ok && (best == "" || key < best) {
			best = key
		}
	}
	if best == "" {
		return ""
	}
	return strings.Join(strings.Fields(fields[best].(string)), " ")
}
