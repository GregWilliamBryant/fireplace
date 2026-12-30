package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/config"
	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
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
// are passed to observe as they arrive. Cancelling ctx ends the session. Denied
// calls are given to record, as in StartGoverned.
func Iterate(ctx context.Context, cfg config.Config, appended, root, turn string, observe func(event.Event), record Recorder) (json.RawMessage, error) {
	for _, arg := range cfg.Args {
		if name, _, _ := strings.Cut(arg, "="); slices.Contains(iterationFlags, name) {
			return nil, fmt.Errorf("refusing to start: config setting \"args\" contains %s, which a loop cannot use", name)
		}
	}
	s, err := StartGoverned(ctx, cfg, appended, root, record)
	if err != nil {
		return nil, err
	}
	defer func() { _ = s.Close() }()
	if err := s.Send(turn); err != nil {
		return nil, fmt.Errorf("send to claude: %w", err)
	}

	var result *event.Completed
	var rejected event.RateLimit
	var paid *usage.LimitError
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
			// There is no setting that permits this. It holds after the result
			// too: the loop's next reading can be a minute old and show room.
			if paid == nil {
				if paid = paidUsage(e); paid != nil {
					s.cancel()
				}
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
	case paid != nil:
		return nil, paid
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

// paidUsage is the limit to wait out if e says paid extra usage is serving the
// session, or would serve its next request, and nil otherwise.
func paidUsage(e event.RateLimit) *usage.LimitError {
	limit := usage.LimitError{Limit: e.Limit, ResetsAt: e.ResetsAt}
	full := false
	for _, w := range []struct {
		limit string
		usage.Window
	}{{usage.FiveHour, e.FiveHour}, {usage.Weekly, e.Weekly}} {
		if w.Used == nil || *w.Used < 100 {
			continue
		}
		if !full || w.ResetsAt.After(limit.ResetsAt) {
			limit.Limit, limit.ResetsAt = w.limit, w.ResetsAt
		}
		full = true
	}
	switch {
	case e.ExtraInUse:
		limit.Message = "the session was stopped: paid extra usage was serving it"
	case full && e.ExtraAllowed && e.Status != "rejected":
		limit.Message = "the session was stopped: a usage limit is full and paid extra usage would serve it"
	default:
		return nil
	}
	return &limit
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
