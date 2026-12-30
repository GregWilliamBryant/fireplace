package claude

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strings"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

const usageTimeout = 20 * time.Second

const usageRequest = `{"type":"control_request","request_id":"fp-usage","request":{"subtype":"get_usage"}}` + "\n"

// ReadUsage asks the claude at path for the account's usage. It sends no prompt,
// so no model is called, and loads no settings or MCP servers, so nothing else
// runs. It does not limit how often it is called: see usage.Reader.
func ReadUsage(ctx context.Context, path string) (usage.Reading, error) {
	ctx, cancel := context.WithTimeout(ctx, usageTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--no-session-persistence", "--strict-mcp-config", "--setting-sources", "")
	cmd.Stdin = strings.NewReader(usageRequest)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = shutdownGrace
	runErr := cmd.Run()
	reading, err := parseUsage(&stdout)
	switch {
	case err == nil:
		return reading, nil
	case ctx.Err() != nil:
		return usage.Reading{}, fmt.Errorf("read usage: %w", ctx.Err())
	case runErr != nil:
		return usage.Reading{}, fmt.Errorf("read usage: %w", exitError(runErr, stderr.String()))
	}
	return usage.Reading{}, fmt.Errorf("read usage: %w", err)
}

func parseUsage(r io.Reader) (usage.Reading, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), maxLine)
	for scanner.Scan() {
		var envelope struct {
			Type     string `json:"type"`
			Response struct {
				Subtype  string          `json:"subtype"`
				Error    string          `json:"error"`
				Response json.RawMessage `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(scanner.Bytes(), &envelope) != nil || envelope.Type != "control_response" {
			continue
		}
		if envelope.Response.Subtype != "success" {
			return usage.Reading{}, errors.New(firstOf(envelope.Response.Error, "claude refused the request"))
		}
		return usageReading(envelope.Response.Response)
	}
	if err := scanner.Err(); err != nil {
		return usage.Reading{}, err
	}
	return usage.Reading{}, errors.New("claude did not answer the request")
}

func usageReading(raw json.RawMessage) (usage.Reading, error) {
	var body struct {
		RateLimits *struct {
			FiveHour   json.RawMessage `json:"five_hour"`
			SevenDay   json.RawMessage `json:"seven_day"`
			ExtraUsage json.RawMessage `json:"extra_usage"`
		} `json:"rate_limits"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return usage.Reading{}, fmt.Errorf("claude's answer was not understood: %w", err)
	}
	if body.RateLimits == nil {
		return usage.Reading{}, errors.New("claude reported no usage limits (is it signed in to a subscription?)")
	}
	reading := usage.Reading{
		FiveHour: usageWindow(body.RateLimits.FiveHour),
		Weekly:   usageWindow(body.RateLimits.SevenDay),
	}
	var extra struct {
		IsEnabled *bool `json:"is_enabled"`
	}
	if json.Unmarshal(body.RateLimits.ExtraUsage, &extra) == nil && extra.IsEnabled != nil {
		reading.Extra = usage.ExtraDisabled
		if *extra.IsEnabled {
			reading.Extra = usage.ExtraEnabled
		}
	}
	if reading.FiveHour.Used == nil && reading.Weekly.Used == nil {
		return usage.Reading{}, errors.New("claude's answer had no utilization fp understands")
	}
	return reading, nil
}

// usageWindow reads one window of a get_usage answer. Each field is taken on
// its own, so one that is missing or malformed leaves the others usable.
func usageWindow(raw json.RawMessage) usage.Window {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return usage.Window{}
	}
	var w usage.Window
	for _, key := range []string{"utilization_precise", "utilization"} {
		if w.Used = percent(fields[key], 1); w.Used != nil {
			break
		}
	}
	var at string
	if json.Unmarshal(fields["resets_at"], &at) == nil {
		if t, err := time.Parse(time.RFC3339, at); err == nil {
			w.ResetsAt = t
		}
	}
	return w
}

// percent reads a utilization, scaled to a percentage, or nil if raw is not one.
func percent(raw json.RawMessage, scale float64) *float64 {
	var v *float64
	if json.Unmarshal(raw, &v) != nil || v == nil || *v < 0 || math.IsInf(*v*scale, 0) {
		return nil
	}
	p := *v * scale
	return &p
}

// rateLimit decodes a rate_limit_event. Its utilizations are fractions, unlike
// those of get_usage.
func rateLimit(raw json.RawMessage) []event.Event {
	var info map[string]json.RawMessage
	if json.Unmarshal(raw, &info) != nil || info == nil {
		return nil
	}
	var e event.RateLimit
	_ = json.Unmarshal(info["status"], &e.Status)
	_ = json.Unmarshal(info["rateLimitType"], &e.Limit)
	e.ResetsAt = unixTime(info["resetsAt"])
	// A request that paid usage served is reported as allowed with overageInUse
	// set; isUsingOverage alone stays false then.
	for _, key := range []string{"isUsingOverage", "overageInUse"} {
		var on bool
		if json.Unmarshal(info[key], &on) == nil && on {
			e.ExtraInUse = true
		}
	}
	var overage string
	_ = json.Unmarshal(info["overageStatus"], &overage)
	e.ExtraAllowed = overage == "allowed" || overage == "allowed_warning"
	var windows map[string]json.RawMessage
	_ = json.Unmarshal(info["unifiedWindows"], &windows)
	e.FiveHour = eventWindow(windows[usage.FiveHour])
	e.Weekly = eventWindow(windows[usage.Weekly])
	return []event.Event{e}
}

func eventWindow(raw json.RawMessage) usage.Window {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return usage.Window{}
	}
	return usage.Window{Used: percent(fields["utilization"], 100), ResetsAt: unixTime(fields["resetsAt"])}
}

func unixTime(raw json.RawMessage) time.Time {
	var seconds int64
	if json.Unmarshal(raw, &seconds) != nil || seconds <= 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}
