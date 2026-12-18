package usage

import "time"

// LimitError reports a session that a usage limit refused or cut off.
type LimitError struct {
	Limit    string    // the limit reached, empty if not reported
	ResetsAt time.Time // when it resets, zero if not reported
	Message  string    // what claude said
}

func (e *LimitError) Error() string {
	if e.Message == "" {
		return "a usage limit was reached"
	}
	return e.Message
}
