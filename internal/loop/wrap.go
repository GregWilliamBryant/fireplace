package loop

import (
	"context"
	"fmt"
)

// Wrap is how fp delivers a branch when it is full: it checks it, has a model
// review it, and queues what the review finds. It also keeps the loop from
// circling without changing anything. A nil Wrap on an Engine leaves all of
// that to the agent.
type Wrap struct {
	// Verify reports why the checked-out branch fails lint, build and test, or
	// nil if it passes.
	Verify func(ctx context.Context) error
	// Deliver queues the checked-out branch, or the parts of it a review named.
	Deliver func(ctx context.Context, h Handoff) error
	// Advance starts the next branch when the checked-out one is queued, and
	// returns its name, or "" when there was nothing to do.
	Advance func(ctx context.Context) (string, error)
	// Fingerprint summarises what an iteration could change: commits, working
	// tree, spec workspace and queue.
	Fingerprint func(ctx context.Context) string
	// Noted is told what fp itself does between iterations.
	Noted func(message string)

	// MaxFix and MaxRework bound the fix and rework iterations a branch gets;
	// MaxParts bounds the units a review may split it into; Stall is how many
	// iterations in a row may change nothing.
	MaxFix, MaxRework, MaxParts, Stall int
}

// Handoff is what a review decided about a branch.
type Handoff struct {
	Spec    string
	Verdict Verdict
	Title   string
	Summary string
	Parts   []Part
}

// wrapState is what the run remembers between iterations about the branch.
type wrapState struct {
	fixes, reworks, misses, idle int
	missing                      string
}

func (w *Wrap) note(format string, args ...any) {
	if w.Noted != nil {
		w.Noted(fmt.Sprintf(format, args...))
	}
}

// plan chooses what the next iteration is for. due is set when the branch is
// full, or the spec is Complete with work not yet queued.
func (w *Wrap) plan(ctx context.Context, st *wrapState, due bool) (kind Kind, detail string, stop string) {
	if !due {
		return KindWork, "", ""
	}
	if st.missing != "" {
		kind, detail, st.missing = KindRework, st.missing, ""
		w.note("branch is incomplete; reworking it")
		return kind, detail, ""
	}
	if err := w.Verify(ctx); err != nil {
		if st.fixes >= w.MaxFix {
			return KindWork, "", fmt.Sprintf("the branch still fails lint, build and test after %d fix iterations: %v", w.MaxFix, err)
		}
		st.fixes++
		w.note("checks fail; starting fix iteration %d of %d", st.fixes, w.MaxFix)
		return KindFix, err.Error(), ""
	}
	w.note("checks pass; reviewing the branch")
	return KindReview, "", ""
}

// after acts on a finished iteration and returns why the run must stop, if it
// must. changed says whether the iteration altered what Fingerprint covers.
func (w *Wrap) after(ctx context.Context, st *wrapState, spec string, kind Kind, report *Report, changed bool) (stop string) {
	switch kind {
	case KindReview:
		st.idle = 0
		if changed {
			return "the review iteration changed the branch or the workspace; a review only reads"
		}
		if report == nil || report.Verdict == "" {
			if st.misses++; st.misses > 2 {
				return "review iterations returned no verdict"
			}
			return ""
		}
		st.misses = 0
		switch report.Verdict {
		case VerdictIncomplete:
			if st.reworks++; st.reworks > w.MaxRework {
				return fmt.Sprintf("the branch is still incomplete after %d rework iterations: %s", w.MaxRework, report.Missing)
			}
			st.missing = report.Missing
			if st.missing == "" {
				st.missing = "finish the unit you are in"
			}
		default:
			title := report.Title
			if report.Verdict == VerdictSplit && title == "" {
				title = report.Parts[0].Title
			}
			if len(report.Parts) > w.MaxParts {
				return fmt.Sprintf("the review proposed %d units; at most %d are allowed", len(report.Parts), w.MaxParts)
			}
			err := w.Deliver(ctx, Handoff{Spec: spec, Verdict: report.Verdict, Title: title, Summary: report.Summary, Parts: report.Parts})
			if err != nil {
				return "could not queue the branch: " + err.Error()
			}
			st.fixes, st.reworks = 0, 0
			w.note("queued the branch (%s)", report.Verdict)
		}
	default:
		if changed {
			st.idle = 0
		} else if st.idle++; w.Stall > 0 && st.idle >= w.Stall {
			return fmt.Sprintf("%d iterations in a row changed nothing: no commit, file, task marker or queue entry", st.idle)
		}
	}
	return ""
}
