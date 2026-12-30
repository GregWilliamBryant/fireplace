package verify

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/claude"
	"github.com/GregWilliamBryant/fireplace/internal/communication"
	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/event"
)

const roundTripTimeout = 2 * time.Minute

type Report struct {
	Version string
	Model   string
	Elapsed time.Duration
}

func Claude(ctx context.Context, cfg config.Config) (Report, error) {
	version, err := version(ctx, cfg.Path)
	if err != nil {
		return Report{}, err
	}
	report, err := roundTrip(ctx, cfg)
	report.Version = version
	return report, err
}

func version(ctx context.Context, path string) (string, error) {
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", fmt.Errorf("run %s --version: %w", path, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func roundTrip(ctx context.Context, cfg config.Config) (Report, error) {
	ctx, cancel := context.WithTimeout(ctx, roundTripTimeout)
	defer cancel()
	session, err := claude.Start(ctx, cfg, communication.Protocol(communication.Unattended, cfg.Structured()))
	if err != nil {
		return Report{}, err
	}
	defer func() { _ = session.Close() }()
	if err := session.Send("Reply with the single word: ok"); err != nil {
		return Report{}, err
	}
	var report Report
	for e := range session.Events() {
		switch e := e.(type) {
		case event.SessionStarted:
			report.Model = e.Model
		case event.Completed:
			report.Elapsed = e.Duration
			if e.IsError {
				return report, fmt.Errorf("claude returned an error: %s", e.Result)
			}
			return report, nil
		case event.Failed:
			return report, e.Err
		}
	}
	return report, fmt.Errorf("claude exited before replying")
}
