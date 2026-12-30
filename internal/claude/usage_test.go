package claude

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/event"
	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

func window(used float64, resets int64) usage.Window {
	return usage.Window{Used: &used, ResetsAt: time.Unix(resets, 0)}
}

const fiveReset, weekReset = 1797503400, 1797645600

func replayUsage(t *testing.T, name string) (limits []event.RateLimit, result event.Completed) {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "usage", name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	events, err := Replay(f)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		switch e := e.(type) {
		case event.RateLimit:
			limits = append(limits, e)
		case event.Completed:
			result = e
		}
	}
	return limits, result
}

func TestDecodesRecordedRateLimits(t *testing.T) {
	refused := func(limit string, resets int64, five, week float64) event.RateLimit {
		return event.RateLimit{Status: "rejected", Limit: limit, ResetsAt: time.Unix(resets, 0),
			FiveHour: window(five, fiveReset), Weekly: window(week, weekReset)}
	}
	tests := []struct {
		file    string
		want    []event.RateLimit
		reached bool
	}{
		{"session-allowed.jsonl", []event.RateLimit{{Status: "allowed", Limit: usage.FiveHour, ResetsAt: time.Unix(fiveReset, 0),
			FiveHour: window(67, fiveReset), Weekly: window(51, weekReset)}}, false},
		{"session-five-hour-limit.jsonl", []event.RateLimit{refused(usage.FiveHour, fiveReset, 100, 51)}, true},
		{"session-weekly-limit.jsonl", []event.RateLimit{refused(usage.Weekly, weekReset, 40, 100)}, true},
		{"session-cut-off.jsonl", []event.RateLimit{
			{Status: "allowed", FiveHour: window(99, fiveReset), Weekly: window(51, weekReset)},
			refused(usage.FiveHour, fiveReset, 100, 51),
		}, true},
		{"session-overage.jsonl", []event.RateLimit{{Status: "allowed", Limit: usage.FiveHour, ResetsAt: time.Unix(fiveReset, 0),
			FiveHour: window(100, fiveReset), Weekly: window(51, weekReset), ExtraInUse: true, ExtraAllowed: true}}, false},
		{"session-no-windows.jsonl", []event.RateLimit{{Status: "allowed"}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			got, result := replayUsage(t, tt.file)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("rate limits\n got %+v\nwant %+v", got, tt.want)
			}
			if result.LimitReached != tt.reached {
				t.Errorf("LimitReached = %v, want %v", result.LimitReached, tt.reached)
			}
		})
	}
}

func TestOtherErrorsAreNotLimits(t *testing.T) {
	for _, line := range []string{
		`{"type":"result","is_error":true,"api_error_status":429,"api_error_type":"rate_limit_error"}`,
		`{"type":"result","is_error":true,"api_error":{"unexpected":"shape"}}`,
		`{"type":"result","is_error":false,"api_error":"usage_limit_reached"}`,
	} {
		events := newDecoder().decode([]byte(line))
		if len(events) != 1 || events[0].(event.Completed).LimitReached {
			t.Errorf("%s: got %#v", line, events)
		}
	}
}

func TestDecodesMalformedRateLimits(t *testing.T) {
	tests := []struct {
		name, info string
		want       []event.Event
	}{
		{"absent", ``, nil},
		{"null", `,"rate_limit_info":null`, nil},
		{"not an object", `,"rate_limit_info":"soon"`, nil},
		{"empty", `,"rate_limit_info":{}`, []event.Event{event.RateLimit{}}},
		{"wrong types", `,"rate_limit_info":{"status":3,"resetsAt":"later","isUsingOverage":"perhaps","unifiedWindows":[]}`, []event.Event{event.RateLimit{}}},
		{"one bad field", `,"rate_limit_info":{"unifiedWindows":{"five_hour":{"utilization":"high","resetsAt":1797503400},"seven_day":{"utilization":0}}}`,
			[]event.Event{event.RateLimit{FiveHour: usage.Window{ResetsAt: time.Unix(fiveReset, 0)}, Weekly: usage.Window{Used: new(float64)}}}},
		{"using overage", `,"rate_limit_info":{"isUsingOverage":true}`, []event.Event{event.RateLimit{ExtraInUse: true}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newDecoder().decode([]byte(`{"type":"rate_limit_event"` + tt.info + `}`))
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestParsesUsage(t *testing.T) {
	recorded, err := os.ReadFile(filepath.Join("testdata", "usage", "get-usage.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseUsage(strings.NewReader("not json\n{\"type\":\"system\"}\n" + string(recorded)))
	if err != nil {
		t.Fatal(err)
	}
	if got.Extra != usage.ExtraDisabled || *got.FiveHour.Used != 67 || *got.Weekly.Used != 51.1 {
		t.Errorf("got %+v", got)
	}
	if got.FiveHour.ResetsAt.Unix() != fiveReset || got.Weekly.ResetsAt.Unix() != weekReset {
		t.Errorf("resets %v and %v", got.FiveHour.ResetsAt, got.Weekly.ResetsAt)
	}
}

func TestParsesPartialUsage(t *testing.T) {
	answer := func(limits string) string {
		return `{"type":"control_response","response":{"subtype":"success","response":{"rate_limits":` + limits + `}}}`
	}
	tests := []struct {
		name, limits string
		five, week   *float64
		extra        usage.Extra
	}{
		{"rounded only", `{"five_hour":{"utilization":12}}`, ptr(12.0), nil, usage.ExtraUnknown},
		{"zero is known", `{"five_hour":{"utilization_precise":0}}`, ptr(0.0), nil, usage.ExtraUnknown},
		{"bad precise falls back", `{"seven_day":{"utilization":7,"utilization_precise":"x"}}`, nil, ptr(7.0), usage.ExtraUnknown},
		{"bad window leaves the other", `{"five_hour":[],"seven_day":{"utilization":7,"resets_at":"whenever"}}`, nil, ptr(7.0), usage.ExtraUnknown},
		{"extra enabled", `{"five_hour":{"utilization":1},"extra_usage":{"is_enabled":true}}`, ptr(1.0), nil, usage.ExtraEnabled},
		{"extra null", `{"five_hour":{"utilization":1},"extra_usage":{"is_enabled":null}}`, ptr(1.0), nil, usage.ExtraUnknown},
		{"extra malformed", `{"five_hour":{"utilization":1},"extra_usage":"off"}`, ptr(1.0), nil, usage.ExtraUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseUsage(strings.NewReader(answer(tt.limits)))
			if err != nil {
				t.Fatal(err)
			}
			want := usage.Reading{FiveHour: usage.Window{Used: tt.five}, Weekly: usage.Window{Used: tt.week}, Extra: tt.extra}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestRejectsUnusableUsage(t *testing.T) {
	loggedOut, err := os.ReadFile(filepath.Join("testdata", "usage", "get-usage-logged-out.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	for name, output := range map[string]string{
		"logged out":        string(loggedOut),
		"no output":         "",
		"truncated":         `{"type":"control_response","response":{"subtype":"suc`,
		"refused":           `{"type":"control_response","response":{"subtype":"error","error":"Unsupported control request subtype: get_usage"}}`,
		"no body":           `{"type":"control_response","response":{"subtype":"success"}}`,
		"no windows":        `{"type":"control_response","response":{"subtype":"success","response":{"rate_limits":{}}}}`,
		"negative":          `{"type":"control_response","response":{"subtype":"success","response":{"rate_limits":{"five_hour":{"utilization":-1}}}}}`,
		"wrong limits type": `{"type":"control_response","response":{"subtype":"success","response":{"rate_limits":7}}}`,
	} {
		if got, err := parseUsage(strings.NewReader(output)); err == nil {
			t.Errorf("%s: want an error, got %+v", name, got)
		}
	}
}

func TestReadUsageRunsClaude(t *testing.T) {
	recorded, err := filepath.Abs(filepath.Join("testdata", "usage", "get-usage.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	got, err := ReadUsage(context.Background(), script("answers", `grep -q get_usage || exit 3`+"\n"+`cat '`+recorded+`'`))
	if err != nil || got.FiveHour.Used == nil {
		t.Fatalf("got %+v, %v", got, err)
	}
	_, err = ReadUsage(context.Background(), script("fails", `echo broken >&2; exit 1`))
	if err == nil || !strings.Contains(err.Error(), "broken") {
		t.Fatalf("want claude's own error, got %v", err)
	}
	if _, err := ReadUsage(context.Background(), filepath.Join(dir, "missing")); err == nil {
		t.Fatal("want an error when claude cannot start")
	}
}
