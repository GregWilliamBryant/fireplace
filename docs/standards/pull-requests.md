# Pull request queue

`fp` queues the pull requests an unattended loop produces and raises them only
when the rules allow. Iterations queue with `fp -prs -queue`; `gh pr create` is
denied by the [unattended policy](unattended-policy.md). `fp` never merges,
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
- `fp -prs -raise` evaluates the queue now. A loop also evaluates it after each
  iteration. An empty queue makes no `gh` request.

## Settings

`prs` in the shared and project-local config (local wins). Absent keys keep the
default; an invalid or unknown setting stops a loop, naming the setting.

| Setting | Default | Meaning |
| --- | --- | --- |
| `prs.hold.start`, `prs.hold.end` | `09:00`, `17:30` | Local `HH:MM` window; end must be after start. `prs.hold: null` disables the rule. |
| `prs.hold.days` | `[]` (every day) | Any of `sun`..`sat`. |
| `prs.maxOpen` | `3` | Raise nothing while the current GitHub user has this many open PRs in the repo (min 1). `null` disables. |
| `prs.size.max` | `200` | Largest size, in added plus deleted lines against the base. |
| `prs.size.tolerance` | `10` | Percent over `max` still treated as within the limit. |
| `prs.size.target` | `100` | Size at which an iteration is told to finish and queue (not above `max`). |
| `prs.size.exclude` | `[]` | Path patterns ignored when measuring. |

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

## Iterations

The iteration prompt carries `target`, `max` and the working branch's size
against its base. At or over `target` the iteration finishes its coherent unit
and queues it. An iteration ending over `max` plus tolerance is recorded in the
loop log (`overrun`) so overruns can be counted.
