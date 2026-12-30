# Loop engine

`internal/loop` runs a spec as a series of iterations, each a new governed Claude
session ([unattended policy](unattended-policy.md)). It keeps no delivery state:
the `**State:**` line of `.local/specs/<name>/spec.md` alone says whether the
spec is Complete, whatever a report claims.

## Selecting a spec

`fp -spec <name>` takes the name of a folder in `.local/specs/` that holds a
`spec.md`; `loop.Find` checks it and `loop.Names` lists them. A loop runs on
Claude's default model: `--model` in the config's `args` is dropped, with a
notice.

## Listing specs

`fp -specs` lists every folder in `.local/specs/`, whether or not it can be read:
`In progress`, `Todo`, any other state, unreadable, then `Complete`. Only a state
of exactly `Complete` counts as finished. It takes no other flag or argument, and
colour is used only on a terminal.

`loop.Spec.Read` is the one reader of `spec.md`, for the listing, the loop and
the header. It takes the first line starting `**State:**` and `**Milestone:**`
(the link text, if it is a link), every `**After:**` line, and the tasks as
described under Status.

## Running spec after spec

`fp -auto` (`loop.Auto`) runs one spec's loop after another, each exactly as
`fp -spec` would: same policy, baseline, lock and log. `-iterations` applies to
each. It asks no model which to take and edits no spec.

- Eligible: state exactly `Todo` or `In progress`, and every spec on its
  `**After:**` line (comma separated names, plain, as code or as links) is
  `Complete`. A missing name or a cycle among unfinished specs skips the spec.
- Order: `In progress` first, then the milestone's place among the `###`
  headings under `## Roadmap` in `docs/project/design.md` (matched by title,
  ignoring `MS n —`; unmatched last), then name. States are read again before
  each choice.
- Only specs present at the start are taken, and none twice. `-dry-run` prints
  the order assuming each spec completes, and the skips; it starts no session.
- It moves on after Complete, Limit, Needs direction and Failed. It ends after
  two Failed in succession, or on Interrupted, Usage limit or Unsupported
  version, which the next spec would meet too. A spec locked by another run is
  passed over.
- The working tree (`git status`, without `.local/tools/fireplace`) must be
  clean to start, and after any spec that did not become Complete. A folder that
  git cannot check is not run.
- The closing report gives each attempted spec's ending, iterations and elapsed
  time (pauses included), why each other unfinished spec was not run, and any
  uncommitted paths. It exits 0 only if the run could start and every spec that
  was eligible at any point in it is `Complete`.

## Iteration prompt

`internal/communication/text/loop.md` is `fp`'s form of the canonical prompt in
[the standards](agentic-project-standards.md), section 10: it names the spec by
path and ends with the promotion check. It goes last in the appended system
prompt, so keep that check as its final line.

`fp` neither reads nor writes `.local/agent/prompt.md`. That file remains the
entry point for external tooling, and anything an engineer adds to it does not
reach `fp -spec`: put such instructions in the spec or in durable documentation.
Whether `fp` should maintain the file is the roadmap's maintained loop prompt
milestone.

## Iteration kinds

An iteration is ordinary work unless `fp` makes it a `fix`, `review` or
`rework` (the request's `kind`, with a `detail`), as described in
[pull-requests.md](pull-requests.md). `fp` chooses the kind; reports cannot. A
review's report adds `verdict`, `title`, `parts` and `missing`. A report from
a review, fix or rework is not compared with the spec's state (it says nothing
about whether the spec is done), and the iteration line shows the kind and the
verdict, such as `review: ok`, where a work iteration shows its outcome. A run can also
end as Needs direction because `fp` stopped it: checks that keep failing, a branch
that stays incomplete, a refused split, a review that changed something, or
iterations that change nothing.

## Contract

- The user turn is `loop.Request` as JSON. The instructions that go with it are
  the iteration prompt.
- The reply is `loop.Report`. Its JSON schema is generated from the type, passed
  with `--json-schema`, and checked again by `fp`. Change the type, not the
  schema; bump `loop.SchemaVersion` for an incompatible change.
- During a loop the report schema replaces the config's `schema`. Merging the two
  would let a user's schema clash with fields `fp` depends on.
- Config `args` that would replace the schema or the appended prompt, or resume
  a session, are refused: they follow `fp`'s own flags, so they would win.
- `internal/loop` reaches Claude only through `loop.Agent`; `claude.Iterate` is
  the implementation.

## Endings

| Ending | Cause |
| --- | --- |
| Complete (exit 0) | The spec's state is Complete |
| Limit | `-iterations` sessions ran (default 50) |
| Needs direction | A report says so, with its reason |
| Failed | Claude could not start, exited non-zero, returned an error or gave no result |
| Unsupported version | A report names a schema version `fp` does not know |
| Interrupted | Ctrl-C or SIGTERM; the session is ended |
| Usage limit | A limit was reached, and either nothing says when it resets or paid extra usage cannot be ruled out |

A session cut off by a usage limit is recorded as `limited`: it is neither a
failure nor an attempt at its task. Before each iteration, the run's first
included, the loop waits out any full 5-hour or weekly window. After a wait it
goes by a new reading, so a limit still reached is waited for again. A cut with
no reset in the future is checked once more after `usage.Interval`, as the
reading may predate it. If its reported reset has passed and no window is full,
one more iteration is tried; a second such cut in a row ends the run.

A loop never works on paid extra usage, and no setting permits it:

- A session is ended, as if a limit had cut it off, when a `rate_limit_event`
  reports paid usage in use, or a full window with `overageStatus` allowing paid
  usage. Events follow the response they describe, so a request that crosses the
  limit unannounced can be paid for before `fp` hears of it.
- After a limit is reached, an iteration starts only if a reading says extra usage
  is off or shows room in both windows. `fp` asks again a few times
  (`paidChecks`), then ends the run as Usage limit.

A session is ended with SIGTERM and killed only if it has not exited shortly
after: killing Claude outright leaves the commands it is running behind. Windows
has no such signal, so there it is killed at once. The session is over only when
Claude has exited, so keep reading its output after cancelling; stop reading
after the grace period, since a process it left behind can hold the output open.

A missing or invalid report is recorded as `unknown` with the reason, and the loop
carries on.

## Status

`fp` reads `spec.md` when an iteration starts and ends, and again each second
while the header is pinned. Tasks are the marked list items under `## Tasks`;
only those with a `T<n>` identifier can be shown or counted.

- Each iteration counts as one attempt, and all its time, against at most one
  task (`worked` in the log).
- That task is the report's, if `spec.md` shows it underway (`[P]` or `[C]`) or
  its marker moved in the iteration. Otherwise `spec.md` decides: a task whose
  marker moved (one still underway first), else the one underway.
- A report that differs from `spec.md`, on the task or on completion, is logged
  as `disagreement` and printed. A task merely added to the list has not moved.
- The header shows the task underway, preferring the one last worked on. During
  an iteration, a task whose marker has moved takes precedence, and the
  iteration counts as an attempt on the task shown.
- The report needs no field for the header beyond the task and outcome.
- Spec time is the sum of iteration times, not time since the first run.

Attempts and times are totalled from `loop.jsonl`, so there is no second store.
Moving or deleting the log resets them.

## Display

A loop's events go through the same timeline and renderer as chat (`feed` in
`internal/presentation`), with a boundary line where each iteration starts and
ended. Everything Claude or a tool wrote has its control characters removed where
rows are drawn. Payloads and the number of activities held are capped
(`bound.go`); activity let go of is kept only as transcript lines, themselves
capped. Usage is shown as described under Usage display.

On a terminal the header is pinned above the activity, rollups are selected and
expanded with chat's keys, and the transcript is printed when the run ends. No
key ends a loop. The display handles no signals and never puts the terminal in
raw mode, which would stop Ctrl-C interrupting `fp` and Claude: it reads keys in
non-canonical mode with `ISIG` on, through a reader that is not a file, since
bubbletea raws any terminal file it is given. Echo is off while it is up: a
typed Enter would otherwise scroll the header away. When output is not a
terminal, each activity is printed as unstyled summary lines once it is over, and
the header as a line at the start and end of each iteration. Terminal behaviour is
tested on a pseudo-terminal, on Linux only
(`cmd/fireplace/terminal_linux_test.go`).

## Usage limits

`internal/usage` holds the types. They come from two places, neither a documented
interface of Claude Code, so each field is read on its own and anything missing
or malformed is unknown, never zero:

- `claude.ReadUsage` sends a `get_usage` control request, which calls no model.
  Utilization is a percentage. Read through one shared `usage.Reader`, which
  keeps requests a minute apart. A signed-out Claude answers successfully with no
  limits.
- A session's `rate_limit_event` is decoded as `event.RateLimit`. Its utilization
  is a fraction, scaled to a percentage when decoded. A request served by paid
  extra usage reports `status: allowed` and `isUsingOverage: false`; only
  `overageInUse` gives it away.

A session refused by a usage limit exits non-zero with a result of subtype
`success`. It is recognised by `api_error: usage_limit_reached`
(`event.Completed.LimitReached`), not by its status, 429, or its text. Recorded
output, and how to recapture it, is in `internal/claude/testdata/usage/`.

Each iteration's record carries the `phase` of the task it worked on and, under
`usage`, what `claude.Meter` measured (`usage.Measurement`). A field that was not
reported is absent (`models` is null), never zero, and records written before
usage was measured have neither key. Tokens and cost are the session's own, but
utilization is the account's, so other sessions are included in its change.
`loop.Derive` totals records by task and by spec, and defines a retry.

## Usage display

The used percentage and reset time of the 5-hour and weekly windows are shown
persistently, in a loop's header and in interactive sessions, as
`5h 42% resets 15:04 · week 18% resets Mon 09:00`. Values come from the shared
`usage.Reader` (polled every 10 seconds, at most one `get_usage` a minute) and
from `rate_limit_event`s, whichever is newer (`usage.Latest`). A window whose
reset has passed, or that was not reported, is shown as `usage unknown`, and
100% appears only when the limit is full. While a loop paces or waits, a line
gives the reason and the time it continues.

When output is not a terminal there are no cursor controls: usage is printed as
a line at the start and end of each iteration and when a pause begins. `fp
"message"` with stdout not a terminal has no usage source, so shows none.

## Estimation and pacing

`loop.Predict` estimates, only from `loop.jsonl` and the current reading, the
percentage points of the 5-hour window and the time one iteration takes, and how
many iterations remain. No model is asked. The basis is the spec's own measured
iterations; failing `minSamples` (3) of those, every spec's; failing those, how
far the current window has moved (`FromWindow`), which never delays before a
change has been observed. At most the latest `maxSamples` (30) are used.

Before each iteration, `Pacer` delays it if the predicted use until the 5-hour
reset exceeds what is left, by just enough that exhaustion is no earlier than
the reset; otherwise there is no delay. Delays fall only between iterations and
never interrupt a running one. The delay is measured from the end of the last
iteration and recalculated from a fresh reading whenever one expires, so other
sessions' use counts. Readings pass through the one-minute `usage.Reader`, so
one may be up to a minute old. A delay reports its measurements and prediction
(`Pause.String`) and is recorded in `pauses.jsonl`, apart from iteration time.
Ctrl-C ends a delay or reset wait as Interrupted; waiting follows the wall
clock, so a suspended machine resumes on time.

If usage cannot be read, or lacks the 5-hour window, the loop reports that once
and carries on unpaced; only after a limit is reached does an unreadable state
stop it (see above).

## Files

Both are under `.local/tools/fireplace/`, which an unattended agent may not write.

- `loop.jsonl`: one `loop.Record` per iteration.
- `pauses.jsonl`: one `loop.PauseRecord` per pacing delay (`pace`) or reset wait (`reset`).
- `locks/<spec>.lock`: an operating-system file lock, so a crash leaves nothing to
  clear. The file itself stays.
