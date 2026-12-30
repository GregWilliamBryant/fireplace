package claude

import (
	"strings"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

// WithoutModel returns args less any --model flag, so that Claude's default
// model applies, and reports whether there was one.
func WithoutModel(args []string) (kept []string, removed bool) {
	for i := 0; i < len(args); i++ {
		name, _, joined := strings.Cut(args[i], "=")
		if name != "--model" {
			kept = append(kept, args[i])
			continue
		}
		removed = true
		if !joined {
			i++ // the model is the next argument
		}
	}
	return kept, removed
}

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
