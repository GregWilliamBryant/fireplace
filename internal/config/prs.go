package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PRs is the `prs` setting: when and how large the pull requests an unattended
// loop produces may be. A nil Hold or MaxOpen disables that rule (`null` in
// the file); absent keys keep the defaults.
type PRs struct {
	Hold    *Hold  `json:"hold"`
	MaxOpen *int   `json:"maxOpen"`
	Size    Size   `json:"size"`
	Review  Review `json:"review"`
	// MaxResolve is the agent attempts a reflow conflict gets before it waits
	// for an engineer.
	MaxResolve int `json:"maxResolve"`
	// Rework is the changed lines in one change to a pull request above which
	// reflowing it through the stack waits for an engineer, unless a comment
	// supports the change.
	Rework int `json:"rework"`
}

// Review is how fp delivers a full branch: it runs the checks, has a model
// review the branch, and queues what the review finds. Enabled false leaves
// queueing to the agent. The limits bound what one branch can cost.
type Review struct {
	Enabled bool `json:"enabled"`
	// MaxParts is the most units a review may split a branch into.
	MaxParts int `json:"maxParts"`
	// MaxFix and MaxRework are the fix and rework iterations a branch gets.
	MaxFix    int `json:"maxFix"`
	MaxRework int `json:"maxRework"`
	// Stall is how many iterations in a row may change nothing before the run
	// stops.
	Stall int `json:"stall"`
}

// Hold is the window in which no pull request is raised. Start and End are
// local 24-hour "HH:MM" times; Days are lower-case three-letter weekday names,
// every day when empty.
type Hold struct {
	Start string   `json:"start"`
	End   string   `json:"end"`
	Days  []string `json:"days"`
}

// Size limits, in added plus deleted lines against the base. Tolerance is a
// percentage over Max that still counts as within the limit.
type Size struct {
	Max       int      `json:"max"`
	Tolerance int      `json:"tolerance"`
	Target    int      `json:"target"`
	Exclude   []string `json:"exclude"`
}

func DefaultPRs() PRs {
	open := 3
	return PRs{
		Hold:       &Hold{Start: "09:00", End: "17:30", Days: []string{}},
		MaxOpen:    &open,
		Size:       Size{Max: 200, Tolerance: 10, Target: 100, Exclude: []string{}},
		MaxResolve: 2,
		Rework:     500,
		Review:     Review{Enabled: true, MaxParts: 3, MaxFix: 2, MaxRework: 2, Stall: 3},
	}
}

// UnmarshalJSON overlays the given keys on the receiver and rejects unknown
// ones, so a typo is not silently ignored.
func (p *PRs) UnmarshalJSON(data []byte) error {
	type plain PRs
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode((*plain)(p)); err != nil {
		return fmt.Errorf("prs: %w", err)
	}
	return nil
}

// Limit is the largest size treated as within the limit.
func (s Size) Limit() int { return s.Max + s.Max*s.Tolerance/100 }

var weekdays = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

// Window returns the hold's start and end as minutes after midnight.
func (h Hold) Window() (start, end int, err error) {
	if start, err = clock(h.Start); err != nil {
		return 0, 0, fmt.Errorf("prs.hold.start: %w", err)
	}
	if end, err = clock(h.End); err != nil {
		return 0, 0, fmt.Errorf("prs.hold.end: %w", err)
	}
	return start, end, nil
}

func clock(s string) (int, error) {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return 0, fmt.Errorf("%q is not an HH:MM time", s)
	}
	return t.Hour()*60 + t.Minute(), nil
}

// Active reports whether now falls in the hold, and when the window ends today.
func (h Hold) Active(now time.Time) (end time.Time, active bool) {
	start, stop, err := h.Window()
	if err != nil {
		return time.Time{}, false
	}
	if len(h.Days) > 0 {
		on := false
		for _, d := range h.Days {
			if weekdays[strings.ToLower(d)] == now.Weekday() {
				on = true
			}
		}
		if !on {
			return time.Time{}, false
		}
	}
	minute := now.Hour()*60 + now.Minute()
	if minute < start || minute >= stop {
		return time.Time{}, false
	}
	y, m, d := now.Date()
	return time.Date(y, m, d, stop/60, stop%60, 0, 0, now.Location()), true
}

// Validate names the first invalid setting.
func (p PRs) Validate() error {
	if p.Hold != nil {
		start, end, err := p.Hold.Window()
		if err != nil {
			return err
		}
		if end <= start {
			return fmt.Errorf("prs.hold: end %s is not after start %s", p.Hold.End, p.Hold.Start)
		}
		for _, d := range p.Hold.Days {
			if _, ok := weekdays[strings.ToLower(d)]; !ok {
				return fmt.Errorf("prs.hold.days: %q is not one of sun, mon, tue, wed, thu, fri, sat", d)
			}
		}
	}
	if p.MaxOpen != nil && *p.MaxOpen < 1 {
		return fmt.Errorf("prs.maxOpen: %d is below 1", *p.MaxOpen)
	}
	for name, v := range map[string]int{"max": p.Size.Max, "tolerance": p.Size.Tolerance, "target": p.Size.Target} {
		if v < 0 {
			return fmt.Errorf("prs.size.%s: %d is negative", name, v)
		}
	}
	if p.Size.Max < 1 {
		return fmt.Errorf("prs.size.max: %d is below 1", p.Size.Max)
	}
	if p.Size.Target > p.Size.Max {
		return fmt.Errorf("prs.size.target: %d is above prs.size.max %d", p.Size.Target, p.Size.Max)
	}
	if p.MaxResolve < 1 {
		return fmt.Errorf("prs.maxResolve: %d is below 1", p.MaxResolve)
	}
	if p.Rework < 1 {
		return fmt.Errorf("prs.rework: %d is below 1", p.Rework)
	}
	r := p.Review
	switch {
	case r.MaxParts < 2:
		return fmt.Errorf("prs.review.maxParts: %d is below 2", r.MaxParts)
	case r.MaxFix < 1:
		return fmt.Errorf("prs.review.maxFix: %d is below 1", r.MaxFix)
	case r.MaxRework < 1:
		return fmt.Errorf("prs.review.maxRework: %d is below 1", r.MaxRework)
	case r.Stall < 2:
		return fmt.Errorf("prs.review.stall: %d is below 2", r.Stall)
	}
	return nil
}
