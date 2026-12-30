package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/communication"
	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

const (
	// minimumVersion is the oldest Claude Code the permission protocol has been
	// verified against.
	minimumVersion   = "2.1.346"
	handshakeTimeout = 30 * time.Second
	hookTimeout      = 60 // seconds; a call with no answer by then is blocked
	spawnDepth       = "CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH"
)

var permissionModes = []string{"manual", "default", "acceptEdits", "auto"}

// protected are Claude's files that govern a run.
var protected = []string{".claude/settings*.json", ".claude/hooks"}

// askTools are also sent to fp as permission requests, so that a call is
// checked even if the hook is lost or another hook rewrites it.
var askTools = []string{"Bash", "Monitor", "PowerShell", "Write", "Edit", "NotebookEdit"}

// ownedFlags are set by fp for a governed session; configuration may not.
var ownedFlags = []string{
	"--permission-mode", "--permission-prompts", "--permission-prompt-tool", "--dangerously-skip-permissions",
	"--allow-dangerously-skip-permissions", "--setting-sources", "--settings", "--allowedTools", "--allowed-tools",
	"--bare", "--safe-mode",
}

// carried are user settings that are not permissions. Loading only project
// settings would lose them, and with them the model Claude would have chosen.
var carried = []string{"model", "effortLevel", "apiKeyHelper", "awsAuthRefresh", "awsCredentialExport"}

// StartGoverned starts an unattended session in which fp makes the final
// decision on every tool call, confined to the repository at root. It refuses
// to start rather than run with weaker control. record, if set, counts every
// call and is given each that is denied.
func StartGoverned(ctx context.Context, cfg config.Config, appended, root string, record Recorder) (*Session, error) {
	mode, err := permissionMode(cfg)
	if err != nil {
		return nil, err
	}
	if err := supported(ctx, cfg.Path); err != nil {
		return nil, err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	rules, err := projectRules(root)
	if err != nil {
		return nil, err
	}
	engine, err := policy.New(root, home, protected, append(slices.Clone(cfg.Deny), rules...))
	if err != nil {
		return nil, err
	}
	settings, err := governedSettings(root, home)
	if err != nil {
		return nil, err
	}
	file, err := temporary(settings)
	if err != nil {
		return nil, err
	}
	args := append(arguments(cfg, strings.TrimSpace(communication.Governed()+"\n\n"+appended)),
		"--permission-mode", mode,
		"--permission-prompts", "host",
		"--permission-prompt-tool", "stdio",
		"--setting-sources", "project",
		"--settings", file,
	)
	g := &gate{engine: engine, log: policy.NewLog(policy.LogPath(root)), dir: root, root: root, danger: record}
	s, err := start(ctx, cfg.Path, root, args, g)
	if err != nil {
		_ = os.Remove(file)
		return nil, err
	}
	s.cleanup = func() { _ = os.Remove(file) }
	return s, nil
}

func permissionMode(cfg config.Config) (string, error) {
	mode := cfg.PermissionMode
	if mode == "" {
		mode = "manual"
	}
	if !slices.Contains(permissionModes, mode) {
		return "", fmt.Errorf("refusing to start: config setting \"permission_mode\" is %q; an unattended run needs one of %s",
			mode, strings.Join(permissionModes, ", "))
	}
	for _, arg := range cfg.Args {
		if name, _, _ := strings.Cut(arg, "="); slices.Contains(ownedFlags, name) {
			return "", fmt.Errorf("refusing to start: config setting \"args\" contains %s, which fp sets itself in an unattended run", name)
		}
	}
	return mode, nil
}

// supported names what an installed Claude lacks for the permission protocol.
// Older versions ignore parts of it silently, so the version is checked too.
func supported(ctx context.Context, path string) error {
	ctx, cancel := context.WithTimeout(ctx, handshakeTimeout)
	defer cancel()
	output := func(flag string) (string, error) {
		out, err := exec.CommandContext(ctx, path, flag).Output()
		if err != nil {
			return "", fmt.Errorf("refusing to start: run %s %s: %w", path, flag, err)
		}
		return string(out), nil
	}
	help, err := output("--help")
	if err != nil {
		return err
	}
	if !strings.Contains(help, "--permission-prompts") {
		return errors.New("refusing to start: this claude has no --permission-prompts host, which unattended runs need; update Claude Code")
	}
	version, err := output("--version")
	if err != nil {
		return err
	}
	if fields := strings.Fields(version); len(fields) == 0 || !atLeast(fields[0], minimumVersion) {
		return fmt.Errorf("refusing to start: claude %s or later is needed for the host permission protocol, found %q",
			minimumVersion, strings.TrimSpace(version))
	}
	return nil
}

func atLeast(version, minimum string) bool {
	have, want := strings.Split(version, "."), strings.Split(minimum, ".")
	for i := range want {
		if i >= len(have) {
			return false
		}
		h, err := strconv.Atoi(have[i])
		w, _ := strconv.Atoi(want[i])
		if err != nil || h < w {
			return false
		}
		if h > w {
			return true
		}
	}
	return true
}

// governedSettings is what fp passes with --settings: the ask rules, and the
// user's settings that loading only project sources would drop.
func governedSettings(root, home string) (map[string]any, error) {
	userDir := os.Getenv("CLAUDE_CONFIG_DIR")
	if userDir == "" {
		userDir = filepath.Join(home, ".claude")
	}
	out := map[string]any{}
	env := map[string]any{}
	// Later files win, as they do in Claude.
	for _, path := range []string{
		filepath.Join(userDir, "settings.json"),
		filepath.Join(root, ".claude", "settings.json"),
		filepath.Join(root, ".claude", "settings.local.json"),
	} {
		data, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var settings map[string]any
		if err := json.Unmarshal(data, &settings); err != nil {
			return nil, fmt.Errorf("invalid Claude settings %s: %w", path, err)
		}
		for _, key := range carried {
			if v, ok := settings[key]; ok {
				out[key] = v
			}
		}
		if vars, ok := settings["env"].(map[string]any); ok {
			maps.Copy(env, vars)
		}
	}
	env[spawnDepth] = "1"
	out["env"] = env
	out["permissions"] = map[string]any{"ask": askTools}
	// Shell commands embedded in skills run without a tool call.
	out["disableSkillShellExecution"] = true
	return out, nil
}

// temporary writes settings to a private file: they may hold secrets, which
// must not appear in the process list.
func temporary(settings map[string]any) (string, error) {
	data, err := json.Marshal(settings)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "fp-settings-*.json")
	if err != nil {
		return "", err
	}
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// register asks Claude to call fp before every tool use, and waits for it to
// agree.
func register(stdin io.Writer, scanner *bufio.Scanner) error {
	const id = "fp-initialize"
	line, err := json.Marshal(map[string]any{
		"type": "control_request", "request_id": id,
		"request": map[string]any{
			"subtype": "initialize",
			"hooks": map[string]any{"PreToolUse": []any{map[string]any{
				"matcher": nil, "timeout": hookTimeout, "onFailure": "block", "hookCallbackIds": []string{hookID},
			}}},
		},
	})
	if err != nil {
		return err
	}
	if _, err := stdin.Write(append(line, '\n')); err != nil {
		return err
	}
	for scanner.Scan() {
		var reply controlResponse
		if json.Unmarshal(scanner.Bytes(), &reply) != nil || reply.Type != "control_response" || reply.Response.RequestID != id {
			continue
		}
		if reply.Response.Subtype != "success" {
			return fmt.Errorf("claude rejected the permission hook: %s", reply.Response.Error)
		}
		return nil
	}
	return errors.New("claude did not accept the permission hook")
}
