# Pull request queue

`fp` queues the pull requests an unattended loop produces and raises them only
when the rules allow. In a loop `fp` itself checks, reviews and queues each full
branch (see Branches and delivery); `gh pr create` and branch changes are denied
by the [unattended policy](unattended-policy.md). `fp` never merges,
never force-pushes and never commits to the default branch. It uses only `git`
and `gh` and stores no credentials.

## Commands

- `fp -prs` lists queued entries and the author's open pull requests (number or
  branch, title, state, age, reason). Read-only; if `gh` is unreachable it lists
  the queue and says review state is unavailable.
- `fp -prs -queue -title <t> -spec <s> [-body <text> | -body-file <path>] [-base <b>] [-branch <b>]`
  records a branch. `-branch` defaults to the checked-out branch, `-base` to the
  nearest queued or open branch it descends from, else the default branch.
  Writes the state file only; re-queueing a branch replaces its unraised entry.
- `fp -prs -raise` evaluates the queue now. A loop also evaluates it before each
  iteration and when it queues a branch, with no background process: while
  fewer than `prs.maxOpen` pull requests are open every time, at the limit only
  if the last evaluation (the state file's `evaluated`) was an hour or more ago.
  An empty queue makes no `gh` request.

## Settings

`prs` in the shared and project-local config (local wins). Absent keys keep the
default; an invalid or unknown setting stops a loop, naming the setting.

| Setting | Default | Meaning |
| --- | --- | --- |
| `prs.hold.start`, `prs.hold.end` | `09:00`, `17:30` | Local `HH:MM` window; end must be after start. `prs.hold: null` disables the rule. |
| `prs.hold.days` | `[]` (every day) | Any of `sun`..`sat`. |
| `prs.maxOpen` | `3` | Raise nothing while the current GitHub user has this many open PRs in the repo (min 1). `null` disables. |
| `prs.rework` | `500` | Changed lines in one change above which, with no supporting comment, a reflow waits for an engineer (`0` disables). |
| `prs.maxResolve` | | Agent attempts at one reflow conflict before the entry needs an engineer. |
| `prs.size.max` | `200` | Largest size, in added plus deleted lines against the base. |
| `prs.size.tolerance` | `10` | Percent over `max` still treated as within the limit. |
| `prs.size.target` | `100` | Size at which an iteration is told to finish and queue (not above `max`). |
| `prs.size.exclude` | `[]` | Path patterns ignored when measuring. |
| `prs.review.enabled` | `true` | `fp` delivers full branches itself. `false` leaves queueing and branching to the agent (and the branch denial still applies). |
| `prs.review.maxParts` | `3` | Most units a review may split a branch into (min 2). |
| `prs.review.maxFix`, `prs.review.maxRework` | `2`, `2` | Fix and rework iterations one branch gets before the run stops needing direction (min 1). |
| `prs.review.stall` | `3` | Iterations in a row that change nothing before the run stops needing direction (min 2). |

## Rule order

1. Hold window: inside it, entries are `held` until the window's end.
2. Open limit: at `maxOpen` or more open PRs, entries are `waiting for slot`.
3. Size: over `max` plus tolerance, the branch is split at commit boundaries
   into two units that each pass `make lint build test`, both queued before
   either is raised. A single oversized commit needs a model request, which is
   reported and not made; an unsplittable branch is `needs engineer` with the
   reason.

One entry is raised per evaluation, oldest first, then the queue is evaluated
again. An entry whose base is another queued entry waits for it. A rule whose
input cannot be determined (`gh` unavailable, unauthenticated, unreadable) is
not satisfied: the entry stays queued and the cause is reported once. A
disabled rule is not evaluated. No rule makes a model request.

## State file

`.local/tools/fireplace/prs.json`, written atomically under a lock so each entry
is raised at most once. `{"version": 1, "entries": [...]}`. An unreadable file or
unknown version is left untouched, nothing is raised and its path is reported.
GitHub is authoritative for pull requests it reports open or merged.

Entry fields: `branch`, `base`, `title`, `body`, `spec`, `queued` (time),
`reason` (why it still waits), `state` (`queued`, `held`, `waiting for slot`,
`needs engineer`), `split` (made by a split), `raised` (time) and `number` once
raised. Titles and branch names follow `[PR NN] <spec>: ...` and
`pr/<NN>-<spec>-<slug>`; `fp` records but does not enforce them.

## When a pull request cannot be raised

- **Merged bases.** GitHub deletes a branch when its pull request merges. Before
  raising an entry, `fp` checks that its base is still on origin. If the base is
  gone and the default branch contains it, the entry is raised against the
  default branch. If the base is gone and not merged, the entry becomes
  `needs engineer`, with the reason.
- **Failures.** A failed push or pull request creation keeps its cause in the
  entry's reason. After 3 consecutive failures the entry becomes `needs
  engineer` and is not tried again by the loop. `fp -prs -raise` tries it again.
  `fp -prs` lists entries that need an engineer first, because everything stacked
  on them waits.
- **Open limit.** GitHub's list of open pull requests can lag a new one, so `fp`
  counts the open pull requests it read at the start of a run plus those it has
  raised since, and never raises past the limit.

## Stack flow

New work branches from the tip of the last unmerged branch (else the default
branch), whatever is checked out, named from the spec; a branch is renamed from
its pull request title when queued, never after it is pushed. Evaluation runs
only when `fp` takes on work, queues, or `-prs -raise` is run; it raises,
monitors and reflows the whole queue and makes no model request to monitor.

- **Monitoring.** For each raised pull request `fp` records, with the time in
  `changes`, a push, a merged base, a close, a review requesting changes and a
  comment.
- **Reflow.** A change is merged into each branch above it in stack order, then
  verified with the checks and pushed; never rebased, never force-pushed. A
  merged base moves its dependants onto the default branch. A conflict or failed
  check starts an agent on that branch only (a temporary worktree), given the
  conflict and the pull request discussion, up to `prs.maxResolve` times, then
  the entry is `needs engineer` and what is above it is left alone.
- **Rework gate.** A change over `prs.rework` lines that no comment supports (or
  that does not answer a requested review) holds the entry as `needs engineer`.
  `fp -prs -raise` is the engineer's answer and the reflow resumes.
- **Visibility.** `fp -prs` shows each entry's base, state and its last change
  and reflow. Each reflow adds a line to `.local/tools/fireplace/reflow.log`
  (time, branch, base, `clean`, `resolved by agent` or `stopped: <why>`).

## Iterations

The iteration prompt carries `target`, `max` and the working branch's size
against its base. An iteration ending over `max` plus tolerance is recorded in the
loop log (`overrun`) so overruns can be counted.

## Branches and delivery

`fp` owns the branches of an unattended run: the agent works on the branch it is
given and cannot create, switch, move or delete one. Size is the committed work
on the branch against its base (the nearest queued ancestor, else the default
branch), so a stack of small branches is measured one at a time. Before each
iteration:

1. If the checked-out branch is queued, `fp` creates `pr/NN-<spec>` from its tip
   and switches to it. Its size starts at 0.
2. If the branch is at or over `target`, or the spec is Complete and work is
   not yet queued, `fp` runs `make lint build test` on the branch tip in a
   separate checkout.
3. If the checks fail, the iteration is a `fix` (`detail` carries the failure).
   After `maxFix` fixes with the checks still failing the run ends as Needs
   direction.
4. If they pass, the iteration is a `review`: the agent changes nothing and
   reports a `verdict`. If anything the iteration could change (commits,
   working tree, spec workspace, queue) differs afterwards, the run stops.
   - `ok`, with a `title`: `fp` queues the branch.
   - `split`, with `parts` (title and last commit of each, two to `maxParts`):
     `fp` queues the units in order. The last commit of a unit must be a commit
     on the branch, units must be non-empty, within the size limit and each pass
     `make lint build test`. Every unit but the last gets a branch
     `<branch>-partN` at its last commit; the last keeps the branch. Nothing is
     pushed or rewritten here. A proposal that fails any of this queues nothing
     and ends the run as Needs direction with the reason.
   - `incomplete`, with `missing`: the next iteration is a `rework` told what is
     missing, then the checks and review run again. After `maxRework` the run
     ends as Needs direction. A review with no verdict is run again, up to
     three times.
5. Queued entries are raised by the rules above.

The agent still may queue by itself with `fp -prs -queue`; the branch is then
advanced at the next iteration. A branch queued by `fp` carries a body naming the
verdict.

The checks use `make lint build test`, so a repository without those targets
needs `prs.review.enabled` set to `false`.

## Stalls

Work, fix and rework iterations that change nothing (no new commit, no working
tree change, no change to the spec workspace or the queue) count against
`prs.review.stall`; at the limit the run ends as Needs direction. A change resets
the count. The loop log records each iteration's `kind` and a review's
`verdict`.
