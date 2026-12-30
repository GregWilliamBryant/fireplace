package claude

// The safety baseline as Claude sees it: deny rules and hooks in a project's
// settings, so that a plain claude session is protected too.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/danger"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

const (
	// hookCommand is run by the shell of Claude's choosing (sh, Git Bash or
	// PowerShell), so it must stay this plain.
	hookCommand     = "fp hook"
	baselineTimeout = 30 // seconds
	// denialPrefix marks a refusal by the baseline hook.
	denialPrefix = "fp baseline: "
	// governedEnv marks the processes of an unattended session.
	governedEnv = "FIREPLACE_GOVERNED"
)

var (
	settingsFile = filepath.Join(".claude", "settings.json")
	// hookFile holds a project's own denials, which the hook and unattended runs
	// apply in addition to the built-in ones.
	hookFile = filepath.Join(".claude", "hooks", "fp-guard.json")
)

// hookEvents run the hook before anything runs: a tool call, or a command that a
// skill injects, which is not a tool call. Claude Code before 2.1.332 warns that
// it does not know the second and ignores it.
var hookEvents = []string{"PreToolUse", "PreSkillShellCommand"}

// Hook answers one call of either event, both of which take a reply in the
// PreToolUse form. It only ever denies: saying nothing leaves
// the call to Claude's own permissions. Every outcome is reported in the reply
// rather than by exit status, which not every shell passes on. record, if set, counts the
// call and is given it if denied; its failing changes nothing but a message to the user.
func Hook(in io.Reader, out io.Writer, record Recorder) error {
	// A payload that cannot be read in full is judged, and refused, as it stands.
	payload, _ := io.ReadAll(in)
	d, h, r := judge(payload)
	countHooked(record, h)
	if d.Allow {
		return nil
	}
	reply := map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": denialPrefix + d.Reason,
	}}
	if err := keepHooked(record, payload, d, h, r); err != nil {
		reply["systemMessage"] = "fp: a denied call was not added to the danger log: " + err.Error()
	}
	return json.NewEncoder(out).Encode(reply)
}

// countHooked counts a call the hook checks, leaving to the gate those it counts.
func countHooked(record Recorder, h hookInput) {
	governed := os.Getenv(governedEnv) != ""
	if record == nil || governed && h.Event != "PreSkillShellCommand" {
		return
	}
	// Nothing here may change the reply. A count that fails is dropped: an
	// allowed call has no reply to report it in.
	defer func() { _ = recover() }()
	mode := "attended"
	if governed {
		mode = "unattended"
	}
	root, _ := projectRoot(h.Cwd)
	_ = record.Checked(danger.Check{Project: root, Session: h.Session, Mode: mode})
}

// keepHooked records a call the hook denies. In an unattended session fp's gate
// is asked about tool calls too and records them, so the hook records only what
// the gate does not see or may not deny.
func keepHooked(record Recorder, payload []byte, d policy.Decision, h hookInput, r policy.Request) (err error) {
	governed := os.Getenv(governedEnv) != ""
	if record == nil || governed && h.Event != "PreSkillShellCommand" && d.Rule != policy.RuleHookUnchecked {
		return nil
	}
	// A crash here would lose the reply, and with it the denial.
	defer func() {
		if failure := recover(); failure != nil {
			err = fmt.Errorf("%v", failure)
		}
	}()
	mode, input := "attended", string(h.ToolInput)
	if governed {
		mode = "unattended"
	}
	if input == "" {
		input = string(payload)
	}
	root, _ := projectRoot(h.Cwd)
	return record.Record(danger.Danger{
		Project: root, Session: h.Session, Mode: mode, Tool: h.ToolName,
		Rule: d.Rule, Risk: d.Risk, Subject: r.Subject(), Input: input,
		Message: d.Reason, Cwd: h.Cwd, Transcript: h.Transcript, CallID: h.ToolUseID,
	})
}

func projectRoot(cwd string) (string, error) {
	if root := os.Getenv("CLAUDE_PROJECT_DIR"); root != "" {
		return root, nil
	}
	if cwd == "" {
		var err error
		if cwd, err = os.Getwd(); err != nil {
			return "", err
		}
	}
	return config.RepoRoot(cwd), nil
}

func judge(payload []byte) (d policy.Decision, h hookInput, r policy.Request) {
	refuse := func(err any) policy.Decision {
		return policy.Refuse(policy.RuleHookUnchecked, fmt.Sprintf("the call cannot be checked: %v", err))
	}
	defer func() {
		if failure := recover(); failure != nil {
			d = refuse(failure)
		}
	}()
	if err := json.NewDecoder(bytes.NewReader(payload)).Decode(&h); err != nil {
		return refuse(err), h, r
	}
	if h.ToolName == "" {
		return refuse("no tool name"), h, r
	}
	root, err := projectRoot(h.Cwd)
	if err != nil {
		return refuse(err), h, r
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return refuse(err), h, r
	}
	rules, err := projectRules(root)
	if err != nil {
		return refuse(err), h, r
	}
	engine, err := policy.New(root, home, protected, rules)
	if err != nil {
		return refuse(err), h, r
	}
	r, err = request(h.ToolName, h.ToolInput, h.Cwd, h.AgentID != "")
	if err != nil {
		return refuse(err), h, r
	}
	return engine.Baseline(r), h, r
}

// projectRules reads the denials in the project's hook file, if it has one.
func projectRules(root string) ([]policy.Rule, error) {
	path := filepath.Join(root, hookFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		Deny []policy.Rule `json:"deny"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields() // a misspelt key must not drop rules
	if err := decoder.Decode(&file); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", path, err)
	}
	return file.Deny, nil
}

// denyRules expresses the parts of the baseline that Claude's rule language can
// say precisely enough; the rest is left to the hook.
func denyRules() []string {
	var rules []string
	for _, words := range policy.DeniedCommands {
		rules = append(rules, "Bash("+strings.Join(words, " ")+" *)")
	}
	for _, branch := range policy.ProtectedBranches {
		rules = append(rules, "Bash(git push * "+branch+")")
	}
	for _, c := range policy.Credentials {
		path := "~/" + c.Path
		if c.Directory {
			path += "/**"
		}
		rules = append(rules, "Read("+path+")", "Edit("+path+")")
	}
	return rules
}

// Installed reports what installing the baseline did.
type Installed struct {
	Settings   string // path of the settings file
	Added      int    // deny rules added
	Hooked     bool   // the hook was registered
	HookFile   string // path of the hook file
	HookExists bool   // it was there already and was left alone
}

// Install adds the baseline to the project in dir, keeping everything already
// there. Running it again changes nothing.
func Install(dir string) (Installed, error) {
	done := Installed{Settings: filepath.Join(dir, settingsFile), HookFile: filepath.Join(dir, hookFile)}
	// Settings are read and merged before anything is written, so that a file
	// that cannot be merged leaves the project untouched.
	merged, err := merge(done.Settings, &done)
	if err != nil {
		return done, err
	}
	if err := os.MkdirAll(filepath.Dir(done.HookFile), 0o755); err != nil {
		return done, err
	}
	f, err := os.OpenFile(done.HookFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	switch {
	case errors.Is(err, fs.ErrExist):
		done.HookExists = true
	case err != nil:
		return done, err
	default:
		_, err = f.WriteString("{\n  \"deny\": []\n}\n")
		if closeErr := f.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return done, err
		}
	}
	if merged == nil {
		return done, nil
	}
	return done, replace(done.Settings, merged)
}

// merge returns the new contents of the settings file, or nil if it already
// holds the baseline.
func merge(path string, done *Installed) ([]byte, error) {
	settings := map[string]any{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, err
	case len(bytes.TrimSpace(data)) > 0:
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.UseNumber()
		if err := decoder.Decode(&settings); err != nil {
			return nil, fmt.Errorf("cannot merge into invalid %s: %w", path, err)
		}
		if _, err := decoder.Token(); err != io.EOF || settings == nil {
			return nil, fmt.Errorf("cannot merge into invalid %s: expected one JSON object", path)
		}
	}
	permissions, err := object(settings, "permissions")
	if err != nil {
		return nil, fmt.Errorf("cannot merge into %s: %w", path, err)
	}
	deny, err := list(permissions, "deny")
	if err != nil {
		return nil, fmt.Errorf("cannot merge into %s: %w", path, err)
	}
	for _, rule := range denyRules() {
		if !slices.Contains(deny, any(rule)) {
			deny = append(deny, rule)
			done.Added++
		}
	}
	permissions["deny"] = deny
	hooks, err := object(settings, "hooks")
	if err != nil {
		return nil, fmt.Errorf("cannot merge into %s: %w", path, err)
	}
	for _, event := range hookEvents {
		before, err := list(hooks, event)
		if err != nil {
			return nil, fmt.Errorf("cannot merge into %s: %w", path, err)
		}
		if !registered(before) {
			done.Hooked = true
			hooks[event] = append(before, map[string]any{
				"matcher": "*",
				"hooks":   []any{map[string]any{"type": "command", "command": hookCommand, "timeout": baselineTimeout}},
			})
		}
	}
	if done.Added == 0 && !done.Hooked {
		return nil, nil
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(settings); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// object returns the object at key, creating it if absent. Anything else there
// is an error, never something to overwrite.
func object(in map[string]any, key string) (map[string]any, error) {
	v, ok := in[key]
	if !ok {
		out := map[string]any{}
		in[key] = out
		return out, nil
	}
	out, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%q is not an object", key)
	}
	return out, nil
}

func list(in map[string]any, key string) ([]any, error) {
	v, ok := in[key]
	if !ok {
		return nil, nil
	}
	out, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%q is not a list", key)
	}
	return out, nil
}

// registered reports whether the hook already runs for every tool. An entry
// narrowed to some tools is the project's own, and is kept beside ours.
func registered(entries []any) bool {
	for _, e := range entries {
		entry, _ := e.(map[string]any)
		if matcher, _ := entry["matcher"].(string); matcher != "" && matcher != "*" {
			continue
		}
		handlers, _ := entry["hooks"].([]any)
		for _, h := range handlers {
			handler, _ := h.(map[string]any)
			if handler["command"] == hookCommand {
				return true
			}
		}
	}
	return false
}

// replace writes path atomically, following a link and keeping the file's mode.
func replace(path string, data []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	mode := fs.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".settings-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(mode)
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
