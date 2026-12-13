package provision

import (
	"fmt"
	"os/exec"

	"fireplace/internal/config"
)

func WorkingFolder(dir, claudePath string) (config.Config, string, error) {
	resolved, err := exec.LookPath(claudePath)
	if err != nil {
		return config.Config{}, "", fmt.Errorf("claude not found (%q): pass --claude <path>", claudePath)
	}
	cfg := config.Default(resolved)
	location, err := config.Save(dir, cfg)
	return cfg, location, err
}
