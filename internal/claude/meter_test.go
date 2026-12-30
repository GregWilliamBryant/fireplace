package claude

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/usage"
)

func TestSpendTellsUnknownFromZero(t *testing.T) {
	tests := []struct{ name, result, want string }{
		{"nothing reported", `{}`, `{"models":null}`},
		{"no model answered", `{"total_cost_usd":0,"usage":{"input_tokens":0,"output_tokens":0},"modelUsage":{}}`,
			`{"models":[],"input_tokens":0,"output_tokens":0,"cost_usd":0}`},
		{"summed over models", `{"total_cost_usd":0.5,"usage":{"input_tokens":1},"modelUsage":{` +
			`"b":{"inputTokens":10,"outputTokens":2,"cacheReadInputTokens":3,"cacheCreationInputTokens":4},` +
			`"a":{"inputTokens":1,"outputTokens":1,"cacheReadInputTokens":1,"cacheCreationInputTokens":1}}}`,
			`{"models":["a","b"],"input_tokens":11,"output_tokens":3,"cache_read_tokens":4,"cache_write_tokens":5,"cost_usd":0.5}`},
		{"one model silent on a kind", `{"modelUsage":{"a":{"inputTokens":1},"b":{"inputTokens":2,"outputTokens":2}}}`,
			`{"models":["a","b"],"input_tokens":3}`},
		{"malformed", `{"total_cost_usd":"lots","usage":[],"modelUsage":7}`, `{"models":null}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(spend([]byte(tt.result)))
			if err != nil || string(got) != tt.want {
				t.Errorf("got %s, %v\nwant %s", got, err, tt.want)
			}
		})
	}
}

func TestMeter(t *testing.T) {
	now := time.Unix(fiveReset-3600, 0)
	reading := usage.Reading{FiveHour: window(60, fiveReset), Weekly: window(50, weekReset), At: now}
	var readErr error
	m := NewMeter(func(context.Context) (usage.Reading, error) { return reading, readErr }, func() time.Time { return now })
	measure := func(ctx context.Context, fixture string, during func()) string {
		t.Helper()
		end := m.Begin(context.Background())
		now = now.Add(2 * time.Minute)
		if fixture != "" {
			limits, result := replayUsage(t, fixture)
			for _, e := range limits {
				m.Observe(e)
			}
			m.Observe(result)
		}
		if during != nil {
			during()
		}
		got, err := json.Marshal(end(ctx))
		if err != nil {
			t.Fatal(err)
		}
		return string(got)
	}
	five, week := `"resets_at":"2026-12-17T10:30:00Z"`, `"resets_at":"2026-12-19T02:00:00Z"`
	check := func(name, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s\n got %s\nwant %s", name, got, want)
		}
	}

	check("cut off", measure(context.Background(), "session-cut-off.jsonl", nil),
		`{"models":["claude-haiku-5-5"],"input_tokens":10,"output_tokens":5,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.0000035,"limit_reached":true,`+
			`"five_hour":{"before":{"used":60,`+five+`},"after":{"used":100,`+five+`}},"weekly":{"before":{"used":50,`+week+`},"after":{"used":51,`+week+`}}}`)

	// The reading is older than what the last session said.
	check("interrupted", measure(cancelledContext(), "", nil),
		`{"models":null,"five_hour":{"before":{"used":100,`+five+`},"after":{}},"weekly":{"before":{"used":51,`+week+`},"after":{}}}`)

	check("silent session, fresh reading", measure(context.Background(), "", func() {
		used := 70.0
		reading = usage.Reading{FiveHour: usage.Window{Used: &used}, At: now}
	}), `{"models":null,"five_hour":{"before":{"used":60,`+five+`},"after":{"used":70}},"weekly":{"before":{"used":50,`+week+`},"after":{}}}`)

	readErr = errors.New("offline")
	reading = usage.Reading{}
	check("nothing known", measure(context.Background(), "", nil),
		`{"models":null,"five_hour":{"before":{},"after":{}},"weekly":{"before":{},"after":{}}}`)

	readErr = nil
	now = time.Unix(fiveReset+1, 0)
	reading = usage.Reading{FiveHour: window(99, fiveReset), Weekly: window(50, weekReset), At: now}
	check("window over", measure(context.Background(), "", nil),
		`{"models":null,"five_hour":{"before":{},"after":{}},"weekly":{"before":{"used":50,`+week+`},"after":{}}}`)
}

func cancelledContext() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}
