package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const folderName = ".fireplace"

type Config struct {
	Path   string          `json:"path"`
	Args   []string        `json:"args"`
	Schema json.RawMessage `json:"schema,omitempty"`
}

func Default(claudePath string) Config {
	return Config{Path: claudePath, Args: []string{}, Schema: json.RawMessage(defaultSchema)}
}

func (c Config) Structured() bool { return len(c.Schema) > 0 }

func Load(dir string) (Config, error) {
	data, err := os.ReadFile(location(dir))
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("no config in %s: run `fp init`", dir)
	}
	if err != nil {
		return Config{}, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("invalid config: %w", err)
	}
	return c, nil
}

func Save(dir string, c Config) (string, error) {
	path := location(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return "", err
	}
	return path, os.WriteFile(path, append(data, '\n'), 0o644)
}

func location(dir string) string { return filepath.Join(dir, folderName, "config.json") }

const defaultSchema = `{
  "type": "object",
  "properties": {
    "summary": {"type": "string", "description": "The outcome, worded per the communication standards in the system prompt. In unattended mode this is the single PASS, FAIL or BLOCKED status line."},
    "details": {"type": "string", "description": "Supporting detail the standards allow. Omit unless needed for a decision, diagnosis or recovery."},
    "next_steps": {"type": "array", "items": {"type": "string"}, "description": "Only actions required from the user. Omit otherwise."}
  },
  "required": ["summary"]
}`
