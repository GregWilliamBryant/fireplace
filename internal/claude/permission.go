package claude

import (
	"encoding/json"
	"fmt"

	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

// The control messages are described in docs/standards/claude-permissions.md.

const hookID = "fp-gate"

type controlRequest struct {
	Type      string          `json:"type"`
	RequestID string          `json:"request_id"`
	Request   json.RawMessage `json:"request"`
}

type permissionRequest struct {
	Subtype   string          `json:"subtype"`
	ToolName  string          `json:"tool_name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	AgentID   string          `json:"agent_id"`
}

type hookInput struct {
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
	ToolUseID string          `json:"tool_use_id"`
	AgentID   string          `json:"agent_id"`
	Cwd       string          `json:"cwd"`
	Event     string          `json:"hook_event_name"`
	Session   string          `json:"session_id"`
	// Transcript is the file Claude is writing the session to.
	Transcript string `json:"transcript_path"`
}

type controlResponse struct {
	Type     string `json:"type"`
	Response struct {
		Subtype   string `json:"subtype"`
		RequestID string `json:"request_id"`
		Response  any    `json:"response,omitempty"`
		Error     string `json:"error,omitempty"`
	} `json:"response"`
}

// Recorder keeps the danger log: the calls denied, and the count of those checked.
type Recorder interface {
	Record(danger.Danger) error
	Checked(danger.Check) error
}

// gate answers Claude's requests to use tools. It is used from one goroutine.
type gate struct {
	engine policy.Engine
	log    *policy.Log
	dir    string // the last working directory Claude reported
	// logged is the last decision recorded for each call, so that a call asked
	// about twice (hook, then permission request) is recorded once.
	logged map[string]string

	// danger, if set, records each denied call and counts every call.
	danger              Recorder
	counted             map[string]bool
	root                string
	session, transcript string
	recorded            map[string]bool
	warning             string // why a danger was not recorded, until reported
	warned              bool
}

// keep records a denial, once for a call asked about twice. A failure changes
// nothing about the decision.
func (g *gate) keep(id string, r policy.Request, input json.RawMessage, d policy.Decision) {
	key := id + " " + r.Subject()
	if g.danger == nil || id != "" && g.recorded[key] {
		return
	}
	if g.recorded == nil {
		g.recorded = map[string]bool{}
	}
	g.recorded[key] = true
	g.attempt("a denied call was not added to the danger log", func() error {
		return g.danger.Record(danger.Danger{
			Project: g.root, Session: g.session, Mode: "unattended", Tool: r.Tool,
			Rule: d.Rule, Risk: d.Risk, Subject: r.Subject(), Input: string(input),
			Message: d.Reason, Cwd: g.dir, Transcript: g.transcript, CallID: id,
		})
	})
}

// count counts a call, once for one asked about twice.
func (g *gate) count(id string) {
	if g.danger == nil || g.counted[id] {
		return
	}
	if id != "" {
		if g.counted == nil {
			g.counted = map[string]bool{}
		}
		g.counted[id] = true
	}
	g.attempt("a call was not counted in the danger log", func() error {
		return g.danger.Checked(danger.Check{Project: g.root, Session: g.session, Mode: "unattended"})
	})
}

// attempt writes to the danger log, keeping its first failure to be reported
// once. A crash is a failure too: here it would lose the reply.
func (g *gate) attempt(what string, write func() error) {
	var err error
	func() {
		defer func() {
			if failure := recover(); failure != nil {
				err = fmt.Errorf("%v", failure)
			}
		}()
		err = write()
	}()
	if err != nil && !g.warned {
		g.warned = true
		g.warning = what + ": " + err.Error()
	}
}

func (g *gate) record(id string, r policy.Request, d policy.Decision) error {
	seen := fmt.Sprintf("%t %s", d.Allow, r.Subject())
	if id != "" && g.logged[id] == seen {
		return nil
	}
	if err := g.log.Append(r, d); err != nil {
		return err
	}
	if g.logged == nil {
		g.logged = map[string]string{}
	}
	g.logged[id] = seen
	return nil
}

// answer returns the reply to a control request, and an event if it denied a
// call. ok is false for lines that are not control requests.
func (g *gate) answer(line []byte) (reply []byte, denied *event.Denied, ok bool) {
	var c controlRequest
	if json.Unmarshal(line, &c) != nil || c.Type != "control_request" {
		return nil, nil, false
	}
	var p permissionRequest
	parseErr := json.Unmarshal(c.Request, &p)
	var response controlResponse
	response.Type = "control_response"
	response.Response.Subtype = "success"
	response.Response.RequestID = c.RequestID

	switch p.Subtype {
	case "can_use_tool":
		d, e := g.decide(p.ToolName, p.Input, p.ToolUseID, p.AgentID, parseErr)
		denied = e
		if d.Allow {
			response.Response.Response = map[string]any{"behavior": "allow", "updatedInput": p.Input}
		} else {
			response.Response.Response = map[string]any{"behavior": "deny", "message": "fp: " + d.Reason}
		}
	case "hook_callback":
		var h hookInput
		var envelope struct {
			Input json.RawMessage `json:"input"`
		}
		err := json.Unmarshal(c.Request, &envelope)
		if err == nil {
			err = json.Unmarshal(envelope.Input, &h)
		}
		if h.Session != "" {
			g.session = h.Session
		}
		if h.Transcript != "" {
			g.transcript = h.Transcript
		}
		if h.Cwd != "" {
			g.dir = h.Cwd
		}
		d, e := g.decide(h.ToolName, h.ToolInput, h.ToolUseID, h.AgentID, err)
		denied = e
		verdict := "deny"
		if d.Allow {
			verdict = "allow"
		}
		response.Response.Response = map[string]any{"hookSpecificOutput": map[string]any{
			"hookEventName": "PreToolUse", "permissionDecision": verdict, "permissionDecisionReason": "fp: " + d.Reason,
		}}
	default:
		response.Response.Subtype = "error"
		response.Response.Error = fmt.Sprintf("fp does not support %q", p.Subtype)
	}
	reply, err := json.Marshal(response)
	if err != nil {
		return nil, denied, true // no reply: Claude blocks the call when it times out
	}
	return reply, denied, true
}

// decide applies the policy and records the decision. Anything that goes wrong
// on the way is a denial.
func (g *gate) decide(tool string, input json.RawMessage, id, agent string, parseErr error) (d policy.Decision, denied *event.Denied) {
	r, err := request(tool, input, g.dir, agent != "")
	if parseErr != nil {
		err = parseErr
	}
	defer func() {
		if failure := recover(); failure != nil {
			d = policy.Refuse(policy.RuleEvaluationFailed, fmt.Sprintf("the policy could not evaluate the request: %v", failure))
		}
		if logErr := g.record(id, r, d); logErr != nil && d.Allow {
			d = policy.Refuse(policy.RuleRecordFailed, "the decision cannot be logged: "+logErr.Error())
		}
		g.count(id)
		if !d.Allow {
			g.keep(id, r, input, d)
			denied = &event.Denied{ID: id, Tool: tool, Target: policy.Summary(r.Subject()), Reason: d.Reason}
		}
	}()
	if err != nil || tool == "" {
		return policy.Refuse(policy.RuleRequestUnparsed, "the permission request cannot be parsed"), nil
	}
	return g.engine.Decide(r), nil
}
