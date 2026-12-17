package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"fireplace/internal/config"
	"fireplace/internal/event"
	"fireplace/internal/usage"
)

// exitGrace is how long claude has to exit after its result before it is ended.
const exitGrace = time.Minute

// iterationFlags would replace the schema or the iteration prompt fp passes, or
// continue an earlier session when each iteration must be a new one.
var iterationFlags = []string{
	"--json-schema", "--append-system-prompt", "--append-system-prompt-file",
	"--continue", "-c", "--resume", "-r", "--session-id", "--fork-session",
}

// Iterate sends one turn to a new governed session and waits for claude to
// finish and exit. It returns the structured output matching cfg.Schema. Events
// are passed to observe as they arrive. Cancelling ctx ends the session.
func Iterate(ctx context.Context, cfg config.Config, appended, root, turn string, observe func(event.Event)) (json.RawMessage, error) {
	for _, arg := range cfg.Args {
		if name, _, _ := strings.Cut(arg, "="); slices.Contains(iterationFlags, name) {
			return nil, fmt.Errorf("refusing to start: config setting \"args\" contains %s, which a loop cannot use", name)
		}
	}
	s, err := StartGoverned(ctx, cfg, appended, root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	if err := s.Send(turn); err != nil {
		return nil, fmt.Errorf("send to claude: %w", err)
	}

	var result *event.Completed
	var rejected event.RateLimit
	var failure error
	var grace *time.Timer
	defer func() {
		if grace != nil {
			grace.Stop()
		}
	}()
	for e := range s.Events() {
		observe(e)
		switch e := e.(type) {
		case event.RateLimit:
			if e.Status == "rejected" {
				rejected = e
			}
		case event.Completed:
			result = &e
			// Nothing more will be said; let claude exit, so its status is known.
			_ = s.stdin.Close()
			if grace == nil {
				grace = time.AfterFunc(exitGrace, s.cancel)
			}
		case event.Failed:
			failure = e.Err
		}
	}
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case result != nil && result.LimitReached:
		return nil, &usage.LimitError{Limit: rejected.Limit, ResetsAt: rejected.ResetsAt, Message: strings.TrimSpace(result.Result)}
	case result != nil && result.IsError:
		exit := ""
		if failure != nil {
			exit = failure.Error()
		}
		return nil, errors.New(firstOf(result.Result, exit, "claude reported an error"))
	case failure != nil:
		return nil, fmt.Errorf("claude failed: %w", failure)
	case result == nil:
		return nil, errors.New("claude ended without a result")
	}
	return result.Structured, nil
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
