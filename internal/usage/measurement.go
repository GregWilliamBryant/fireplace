package usage

import "time"

// Spend is what a session reported using. A nil field was not reported, which
// is not the same as zero.
type Spend struct {
	Models     []string `json:"models"` // nil if unknown, empty if no model answered
	Input      *int64   `json:"input_tokens,omitempty"`
	Output     *int64   `json:"output_tokens,omitempty"`
	CacheRead  *int64   `json:"cache_read_tokens,omitempty"`
	CacheWrite *int64   `json:"cache_write_tokens,omitempty"`
	Cost       *float64 `json:"cost_usd,omitempty"` // Claude's estimate of the tokens' value
}

// Point is a window as it was known at one moment.
type Point struct {
	Used     *float64   `json:"used,omitempty"`
	ResetsAt *time.Time `json:"resets_at,omitempty"`
}

// Change is a window on either side of a piece of work.
type Change struct {
	Before Point `json:"before"`
	After  Point `json:"after"`
}

// Measurement is what one session used, and what it did to the limits.
type Measurement struct {
	Spend
	LimitReached bool   `json:"limit_reached,omitempty"`
	Session      string `json:"session,omitempty"` // the session id, for finding its transcript
	FiveHour     Change `json:"five_hour"`
	Weekly       Change `json:"weekly"`
}
