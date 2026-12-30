package provision

import (
	"fmt"
	"os/exec"

	"github.com/GregWilliamBryant/fireplace/internal/config"
)

// WorkingFolder writes the project-local config, or keeps the one already there.
// claudePath is empty unless the caller chose one. wrote is false if nothing
// changed.
func WorkingFolder(dir, claudePath string) (cfg config.Config, location string, wrote bool, err error) {
	resolved := ""
	if claudePath != "" {
		if resolved, err = exec.LookPath(claudePath); err != nil {
			return cfg, "", false, fmt.Errorf("claude not found (%q): pass -claude <path>", claudePath)
		}
	}
	location, exists, wrote, err := config.Keep(dir, resolved)
	if err != nil {
		return cfg, location, false, err
	}
	if exists {
		cfg, err = config.Load(dir)
		return cfg, location, wrote, err
	}
	if resolved == "" {
		if resolved, err = exec.LookPath("claude"); err != nil {
			return cfg, "", false, fmt.Errorf("claude not found (%q): pass -claude <path>", "claude")
		}
	}
	cfg = config.Default(resolved)
	location, err = config.Save(dir, cfg)
	return cfg, location, err == nil, err
}
