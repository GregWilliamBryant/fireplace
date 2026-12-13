package claude

import "fireplace/internal/config"

func arguments(cfg config.Config, appended string) []string {
	args := []string{
		"--print",
		"--input-format", "stream-json",
		"--output-format", "stream-json",
		"--verbose",
		"--include-partial-messages",
	}
	if cfg.Structured() {
		args = append(args, "--json-schema", string(cfg.Schema))
	}
	if appended != "" {
		args = append(args, "--append-system-prompt", appended)
	}
	return append(args, cfg.Args...)
}
