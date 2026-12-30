package claude

import (
	"encoding/json"

	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

// toolActions says what each of Claude's tools does. A tool that is not listed
// has no action, which the policy denies.
var toolActions = map[string]policy.Action{
	"Read": policy.Read, "Glob": policy.Read, "Grep": policy.Read, "NotebookRead": policy.Read, "LSP": policy.Read,
	"Write": policy.Write, "Edit": policy.Write, "MultiEdit": policy.Write, "NotebookEdit": policy.Write,
	"Bash": policy.Run, "Monitor": policy.Run,
	"Agent": policy.Delegate, "Task": policy.Delegate,
	"WebFetch": policy.Fetch, "WebSearch": policy.Fetch,
	"TodoWrite": policy.Internal, "TaskCreate": policy.Internal, "TaskUpdate": policy.Internal,
	"TaskGet": policy.Internal, "TaskList": policy.Internal, "TaskOutput": policy.Internal,
	"TaskStop": policy.Internal, "BashOutput": policy.Internal, "KillShell": policy.Internal,
	"ToolSearch": policy.Internal, "Skill": policy.Internal, "ListAgents": policy.Internal,
	"ReportFindings": policy.Internal, "EnterPlanMode": policy.Internal, "ExitPlanMode": policy.Internal,
	structuredOutputTool: policy.Internal,
	"AskUserQuestion":    policy.Ask,
}

type toolInput struct {
	Command      string `json:"command"`
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
	Path         string `json:"path"`
	Isolation    string `json:"isolation"`
}

// request describes one Claude tool call in the policy's terms.
func request(tool string, input json.RawMessage, dir string, subagent bool) (policy.Request, error) {
	r := policy.Request{Action: toolActions[tool], Tool: tool, Dir: dir, Input: string(input), Subagent: subagent}
	var in toolInput
	if err := json.Unmarshal(input, &in); err != nil {
		return r, err
	}
	switch r.Action {
	case policy.Run:
		r.Command = in.Command
	case policy.Write:
		r.Path = in.FilePath
		if tool == "NotebookEdit" {
			r.Path = in.NotebookPath
		}
	case policy.Read:
		r.Path = in.FilePath
		if r.Path == "" {
			r.Path = in.Path
		}
	case policy.Delegate:
		// Isolated sub-agents run in another checkout or in the cloud.
		if in.Isolation != "" {
			r.Action, r.Tool = "", tool+" with "+in.Isolation+" isolation"
		}
	}
	return r, nil
}
