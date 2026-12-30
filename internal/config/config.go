package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/GregWilliamBryant/fireplace/internal/policy"
)

const toolName = "fireplace"

type Config struct {
	Path   string          `json:"path"`
	Args   []string        `json:"args"`
	Schema json.RawMessage `json:"schema,omitempty"`
	// PermissionMode and Deny govern unattended runs only.
	PermissionMode string        `json:"permission_mode,omitempty"`
	Deny           []policy.Rule `json:"deny,omitempty"`
	PRs            PRs           `json:"prs"`
}

func Default(claudePath string) Config {
	return Config{Path: claudePath, Args: []string{}, Schema: json.RawMessage(defaultSchema), PRs: DefaultPRs()}
}

func (c Config) Structured() bool { return len(c.Schema) > 0 }

// Load returns the defaults, overlaid by the shared user config, overlaid by
// the project-local config. Missing files are not an error; invalid ones are.
func Load(dir string) (Config, error) {
	c := Default("claude")
	if shared, err := sharedPath(); err == nil {
		if err := overlay(shared, &c); err != nil {
			return Config{}, err
		}
	}
	if err := overlay(localPath(dir), &c); err != nil {
		return Config{}, err
	}
	return c, nil
}

func overlay(path string, c *Config) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	// Deny rules accumulate across files, so one cannot drop another's.
	earlier := c.Deny
	c.Deny = nil
	if err := json.Unmarshal(data, c); err != nil {
		return fmt.Errorf("invalid config %s: %w", path, err)
	}
	c.Deny = append(earlier, c.Deny...)
	return nil
}

// Keep leaves an existing project-local config in place, changing only the
// claude path if one is given. exists is false if there is none yet.
func Keep(dir, claudePath string) (path string, exists, changed bool, err error) {
	path = localPath(dir)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, false, false, nil
	}
	if err != nil {
		return path, false, false, err
	}
	var settings map[string]json.RawMessage
	if err := json.Unmarshal(data, &settings); err != nil {
		return path, true, false, fmt.Errorf("invalid config %s: %w", path, err)
	}
	quoted, err := json.Marshal(claudePath)
	if err != nil || claudePath == "" || string(settings["path"]) == string(quoted) {
		return path, true, false, err
	}
	if settings == nil {
		settings = map[string]json.RawMessage{}
	}
	settings["path"] = quoted
	if data, err = json.MarshalIndent(settings, "", "  "); err != nil {
		return path, true, false, err
	}
	return path, true, true, writeAtomic(path, append(data, '\n'))
}

// Save writes the project-local config atomically and returns its path.
func Save(dir string, c Config) (string, error) {
	path := localPath(dir)
	if _, err := os.Stat(path); err == nil {
		if err := overlay(path, &Config{}); err != nil {
			return "", err
		}
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	return path, writeAtomic(path, append(data, '\n'))
}

func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func sharedPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tools", toolName, "config.json"), nil
}

func localPath(dir string) string {
	return filepath.Join(RepoRoot(dir), ".local", "tools", toolName, "config-local.json")
}

// RepoRoot is the repository holding dir, or dir itself outside one.
func RepoRoot(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}

const defaultSchema = `{
  "type": "object",
  "properties": {
    "summary": {"type": "string", "description": "The outcome, worded per the communication standards in the system prompt. In unattended mode this is the single PASS, FAIL or BLOCKED status line."},
    "details": {"type": "string", "description": "Supporting detail the standards allow. Omit unless needed for a decision, diagnosis or recovery."},
    "next_steps": {"type": "array", "items": {"type": "string"}, "description": "Only actions required from the user. Omit otherwise."}
  },
  "required": ["summary"]
}`
