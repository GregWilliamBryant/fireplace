package presentation

import (
	"time"

	"fireplace/internal/activity"
)

const (
	defaultMinVisible = time.Second
	defaultRollup     = 5 * time.Second
	flashDuration     = 400 * time.Millisecond
	recentActivities  = 6
)

type Pacing struct {
	MinVisible time.Duration
	Rollup     time.Duration
}

func (p Pacing) withDefaults() Pacing {
	if p.MinVisible <= 0 {
		p.MinVisible = defaultMinVisible
	}
	if p.Rollup <= 0 {
		p.Rollup = defaultRollup
	}
	return p
}

type phase int

const (
	live phase = iota
	settled
	rolled
)

func phaseOf(a activity.Activity, superseded bool, now time.Time, p Pacing) phase {
	switch {
	case a.Running():
		return live
	case a.Pinned:
		return settled
	}
	age := now.Sub(a.Finished)
	switch {
	case age < p.MinVisible:
		return settled
	case superseded || age >= p.Rollup:
		return rolled
	}
	return settled
}

func holds(a activity.Activity, superseded bool, now time.Time, p Pacing) bool {
	burstable := a.Kind == activity.Investigate || a.Kind == activity.Implement || a.Kind == activity.Other
	return burstable && !a.Running() && !superseded && !a.Finished.IsZero() && now.Sub(a.Finished) < p.MinVisible
}
