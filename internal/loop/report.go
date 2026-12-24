package loop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// SchemaVersion is the version of the iteration request and loop report.
const SchemaVersion = 1

// Request is what fp sends Claude to start an iteration.
type Request struct {
	SchemaVersion int       `json:"schema_version"`
	Spec          string    `json:"spec"`
	Iteration     int       `json:"iteration"`
	Limit         int       `json:"limit"`
	Previous      *Previous `json:"previous,omitempty"`
	Branch        *Branch   `json:"branch,omitempty"`
	// Kind is what this iteration is for; absent means ordinary work.
	Kind Kind `json:"kind,omitempty"`
	// Detail is what Kind needs to know: the failing checks for a fix, what is
	// missing for a rework.
	Detail string `json:"detail,omitempty"`
}

// Kind is what an iteration is for. fp chooses it; the agent never does.
type Kind string

const (
	// KindWork is ordinary delivery of the spec.
	KindWork Kind = ""
	// KindFix makes a branch that is due for review pass lint, build and test.
	KindFix Kind = "fix"
	// KindReview reads the branch and gives a verdict. It changes nothing.
	KindReview Kind = "review"
	// KindRework finishes a branch the review found incomplete.
	KindRework Kind = "rework"
)

// Branch is the working branch's size against its base and the limits on a
// pull request. Limit is Max plus the tolerance.
type Branch struct {
	Base        string `json:"base"`
	Size        int    `json:"size"`
	Target      int    `json:"target"`
	Max         int    `json:"max"`
	Limit       int    `json:"limit"`
	Instruction string `json:"instruction,omitempty"`
	// Queued is set when the checked-out branch is already in the pull request
	// queue. It is for fp and is not sent.
	Queued bool `json:"-"`
}

// Instruct sets what the iteration should do about the branch's size.
func (b *Branch) Instruct() {
	b.Instruction = ""
	if b.Size >= b.Target {
		b.Instruction = "The branch is at or over the target size: finish your coherent unit, queue it with `fp -prs -queue`, and do not start further tasks on this branch."
	}
}

// Previous is how the last iteration ended.
type Previous struct {
	Outcome Outcome `json:"outcome"`
	Task    string  `json:"task,omitempty"`
	Summary string  `json:"summary,omitempty"`
	Error   string  `json:"error,omitempty"`
}

type Outcome string

const (
	Progress       Outcome = "progress"
	Complete       Outcome = "complete"
	NeedsDirection Outcome = "needs-direction"
)

// Outcomes fp records itself; a report cannot state them.
const (
	Unknown     Outcome = "unknown"
	Failed      Outcome = "failed"
	Interrupted Outcome = "interrupted"
	Limited     Outcome = "limited" // cut off by a usage limit
)

// Report is what Claude returns at the end of an iteration. Its JSON schema is
// generated from this type: fields without omitempty are required.
type Report struct {
	SchemaVersion int      `json:"schema_version" enum:"1" desc:"Version of this report"`
	Outcome       Outcome  `json:"outcome" enum:"progress,complete,needs-direction" desc:"progress: work remains; complete: the spec is Complete; needs-direction: no authorised work remains without the engineer (exceptional)"`
	Task          string   `json:"task,omitempty" desc:"Identifier of the task you were working on, such as T2"`
	Markers       []Marker `json:"markers" desc:"Task markers you changed in this iteration; empty if none"`
	Summary       string   `json:"summary" desc:"One line: what this iteration achieved"`
	Reason        string   `json:"reason,omitempty" desc:"Required with needs-direction: what the engineer must decide or provide"`
	Verdict       Verdict  `json:"verdict,omitempty" enum:"ok,split,incomplete" desc:"Review iterations only: ok, the branch is one complete unit; split, it is several units; incomplete, a unit is unfinished"`
	Title         string   `json:"title,omitempty" desc:"Review iterations only, with ok: the pull request title, without the spec name"`
	Parts         []Part   `json:"parts,omitempty" desc:"Review iterations only, with split: the units in order, at most the number the request allows"`
	Missing       string   `json:"missing,omitempty" desc:"Review iterations only, with incomplete: what must be finished, in one line"`
}

// Verdict is a review's judgement of a branch.
type Verdict string

const (
	VerdictOK         Verdict = "ok"
	VerdictSplit      Verdict = "split"
	VerdictIncomplete Verdict = "incomplete"
)

// Part is one unit of a branch a review proposes to split.
type Part struct {
	Title   string `json:"title" desc:"The pull request title for this unit, without the spec name"`
	Through string `json:"through" desc:"The commit that ends this unit; for the last unit, the branch tip"`
}

// Marker is a task marker as it now stands.
type Marker struct {
	Task   string `json:"task" desc:"Task identifier, such as T2"`
	Marker string `json:"marker" enum:"[ ],[P],[C],[X]" desc:"The marker the task has now"`
}

// VersionError reports a loop report written to a schema fp does not know.
type VersionError struct{ Got string }

func (e VersionError) Error() string {
	return fmt.Sprintf("the loop report has schema version %s; this fp supports version %d", e.Got, SchemaVersion)
}

// Decode validates structured output against the report's schema.
func Decode(raw json.RawMessage) (Report, error) {
	var r Report
	if len(raw) == 0 || string(raw) == "null" {
		return r, errors.New("claude returned no structured output")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return r, fmt.Errorf("the loop report is not JSON: %w", err)
	}
	if object, ok := value.(map[string]any); ok {
		if v, ok := object["schema_version"].(float64); ok && v != SchemaVersion {
			return r, VersionError{Got: fmt.Sprint(v)}
		}
	}
	if err := reportSchema.check("report", value); err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, fmt.Errorf("the loop report cannot be decoded: %w", err)
	}
	r.Summary, r.Reason = strings.TrimSpace(r.Summary), strings.TrimSpace(r.Reason)
	switch {
	case r.Summary == "":
		return r, errors.New("report.summary is empty")
	case strings.ContainsAny(r.Summary, "\r\n"):
		return r, errors.New("report.summary is more than one line")
	case r.Outcome == NeedsDirection && r.Reason == "":
		return r, errors.New("report.reason is required when the outcome is needs-direction")
	case r.Verdict == VerdictOK && strings.TrimSpace(r.Title) == "":
		return r, errors.New("report.title is required with the verdict ok")
	case r.Verdict == VerdictSplit && len(r.Parts) < 2:
		return r, errors.New("report.parts needs at least two units with the verdict split")
	}
	for i, p := range r.Parts {
		if strings.TrimSpace(p.Title) == "" || strings.TrimSpace(p.Through) == "" {
			return r, fmt.Errorf("report.parts[%d] needs a title and a commit", i)
		}
	}
	return r, nil
}
