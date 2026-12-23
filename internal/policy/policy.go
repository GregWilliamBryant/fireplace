// Package policy decides what an unattended agent may do. It knows nothing about
// any particular agent: an adapter describes each tool call as a Request.
//
// It is a policy over what a call says it will do, not a sandbox. A program the
// agent is allowed to run can still do anything the user can.
package policy

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Action is what a tool call does, in agent-neutral terms. The zero value is an
// action the policy cannot evaluate, which is denied.
type Action string

const (
	Read     Action = "read"
	Write    Action = "write"
	Run      Action = "run"      // a shell command
	Delegate Action = "delegate" // start a sub-agent
	Fetch    Action = "fetch"    // read from the network
	Internal Action = "internal" // the agent's own bookkeeping
	Ask      Action = "ask"      // wait for a person
)

type Request struct {
	Action   Action
	Tool     string // the agent's name for the tool, for reasons and logs
	Path     string // Read and Write
	Command  string // Run
	Dir      string // working directory of the call; the repository root if empty
	Input    string // the call's input as the agent gave it
	Subagent bool
}

// Subject is the part of the request that rules match and logs summarise: the
// command or path, or the whole input of a call that has neither.
func (r Request) Subject() string {
	switch {
	case r.Command != "":
		return r.Command
	case r.Path != "":
		return r.Path
	}
	return r.Input
}

type Decision struct {
	Allow  bool
	Reason string
	// Rule and Risk classify a denial; both are empty on an allow.
	Rule RuleID
	Risk Risk
}

func allow() Decision { return Decision{Allow: true, Reason: "allowed by policy"} }

func deny(rule RuleID, format string, args ...any) Decision {
	return Refuse(rule, fmt.Sprintf(format, args...))
}

// Engine is what an adapter needs from a policy.
type Engine interface {
	Decide(Request) Decision
}

// Rule is an extra denial added by configuration. There is no way to express an
// allowance, so configuration cannot remove a built-in denial.
type Rule struct {
	Action Action `json:"action,omitempty"` // empty applies to every action
	Match  string `json:"match"`            // regular expression over the command or path
	Reason string `json:"reason,omitempty"`
}

type compiled struct {
	Rule
	expression *regexp.Regexp
}

// Policy is the built-in denials plus configured rules, for one repository.
type Policy struct {
	root     string
	home     string
	protect  []string // path patterns that may not be written
	mentions []string // the fixed start of each protected pattern
	rules    []compiled
}

var actions = []Action{Read, Write, Run, Delegate, Fetch, Internal, Ask}

// New returns a policy confining writes to root. home is the user's home
// directory, used to expand "~". protect adds path patterns, such as an agent's
// settings, to those that may not be written.
func New(root, home string, protect []string, rules []Rule) (*Policy, error) {
	if root == "" {
		return nil, fmt.Errorf("policy needs a repository root")
	}
	p := &Policy{root: resolve(root), home: home}
	for _, guard := range append(slices.Clone(ownFiles), protect...) {
		guard = strings.ToLower(guard)
		p.protect = append(p.protect, guard)
		fixed, _, _ := strings.Cut(guard, "*")
		p.mentions = append(p.mentions, fixed)
	}
	for _, r := range rules {
		if r.Action != "" && !slices.Contains(actions, r.Action) {
			return nil, fmt.Errorf("policy rule %q: unknown action %q", r.Match, r.Action)
		}
		if r.Match == "" {
			return nil, fmt.Errorf("policy rule without a match expression")
		}
		expression, err := regexp.Compile(r.Match)
		if err != nil {
			return nil, fmt.Errorf("policy rule %q: %w", r.Match, err)
		}
		p.rules = append(p.rules, compiled{Rule: r, expression: expression})
	}
	return p, nil
}

func (p *Policy) Decide(r Request) Decision {
	if (r.Action == Read || r.Action == Write) && r.Path != "" {
		if d := p.secret(p.absolute(r.Path, p.directory(r)), r.Path); !d.Allow {
			return d
		}
	}
	if d := p.builtin(r); !d.Allow {
		return d
	}
	return p.configured(r)
}

// configured applies the rules added by configuration.
func (p *Policy) configured(r Request) Decision {
	for _, rule := range p.rules {
		if (rule.Action == "" || rule.Action == r.Action) && rule.expression.MatchString(p.relative(r)) {
			reason := rule.Reason
			if reason == "" {
				reason = "matches " + rule.Match
			}
			return deny(RuleProjectRule, "project rule: %s", reason)
		}
	}
	return allow()
}

func (p *Policy) builtin(r Request) Decision {
	switch r.Action {
	case Read, Fetch, Internal:
		return allow()
	case Write:
		return p.write(r)
	case Run:
		if strings.TrimSpace(r.Command) == "" {
			return deny(RuleCommandMissing, "no command to evaluate")
		}
		return p.command(r, true)
	case Delegate:
		if r.Subagent {
			return deny(RuleSubagentNested, "sub-agents may not start further sub-agents; do the work directly")
		}
		return allow()
	case Ask:
		return deny(RuleQuestionUnattended, "this run is unattended and nobody can answer; decide, record the question in the spec workspace and continue")
	}
	return deny(RuleToolUnknown, "fp has no rule for the tool %q, so it is not available unattended", r.Tool)
}

// relative is the subject rules are matched against: paths inside the repository
// are given relative to it, with forward slashes.
func (p *Policy) relative(r Request) string {
	if r.Command != "" || r.Path == "" {
		return r.Subject()
	}
	if rel, ok := p.within(p.absolute(r.Path, p.directory(r))); ok {
		return rel
	}
	return r.Path
}
