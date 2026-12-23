# Specification — Manage pull requests

**State:** Complete

**Milestone:** [Spec discovery and agentic loops](/docs/project/design.md#roadmap)

## Intent

Make the pull requests an unattended loop produces small, timely and few enough
to review. Today an iteration opens a pull request whenever it reaches "a solid
working point" (`.local/agent/prompt.md`), with no size, timing or count
control. Of the 16 stacked spec pull requests so far, 10 changed more than 200
lines and 4 more than 700 (see the outcome below).

Instead, a pull request is first queued inside `fp`. `fp` raises it only when
configured rules allow: outside a working-hours window, with the engineer's
open pull requests under a limit, and within a size limit. An oversized branch is
split into two functional pull requests. Iterations are told the limits so they
produce smaller steps in the first place. `fp -prs` shows what is queued and what
is in review.

The behaviours are configuration with defaults, so a repository or engineer
changes a number without changing code.

### Known starting facts

As of 2026-12-23; verify against the code.

- The loop agent raises pull requests itself with `gh`, following
  `.local/agent/prompt.md` (hand-maintained until the maintained-prompt
  milestone). Branches are named `pr/<NN>-<spec>-<slug>`; each branches from the
  previous one and its pull request is based on it, so the stack merges in order.
  The agent never merges and never force-pushes.
- Pull requests currently carry the title `[PR NN] <spec>: <what it delivers>`.
- `fp` builds the iteration prompt (`internal/loop`). Config is shared
  `~/.config/tools/fireplace/config.json` plus project-local
  `.local/tools/fireplace/config-local.json`, which wins; missing config means
  defaults. Repo-local state belongs under `.local/tools/fireplace/`.
- The unattended policy (`internal/policy`) decides every tool call of an
  unattended session, including `gh` commands.

## Requirements

### Queue

- When a loop iteration produces a pull request, `fp` shall place it in a queue
  before any pull request is opened for it.
- Each queue entry shall record the branch, base branch, title, body, spec, the
  time it was queued and the reason it is still waiting.
- While a queue entry's base is another queued entry, `fp` shall not raise it
  before the entry it is based on has been raised.
- When the rules allow it, `fp` shall raise the oldest raisable entry, one entry
  per evaluation, and shall re-evaluate after each raise.
- `fp` shall not merge a pull request, shall not force-push, and shall not commit
  to the default branch.
- Where the queue is empty, `fp` shall perform no rule evaluation and no `gh`
  request.

### Rules, in this order

- Where `prs.hold` is configured, while the local time is within its window on
  one of its days, `fp` shall not raise a pull request and shall mark entries as
  held until the window's end. The default window is 09:00 to 17:30, every day.
- Where `prs.maxOpen` is configured, while the number of open pull requests
  authored by the current GitHub user in the repository is `maxOpen` or more,
  `fp` shall not raise a pull request and shall mark entries as waiting for a
  slot. The default is 3.
- The size of a pull request shall be its added plus deleted lines against its
  base, ignoring paths matching `prs.size.exclude` (default none).
- While a branch's size is at most `prs.size.max` plus `prs.size.tolerance`
  percent, `fp` shall treat it as within the limit. Defaults: `max` 200,
  `tolerance` 10, `target` 100.
- When a branch exceeds the limit, `fp` shall split it into two pull requests,
  each a functional unit whose tests pass on its own, and queue both in order,
  before raising either.
- If a branch cannot be split into two units that each pass `make lint build
  test`, then `fp` shall raise nothing for it, mark it as needing the engineer
  and say why.
- If a rule's input cannot be determined (`gh` unavailable, unauthenticated or
  its output unreadable), then `fp` shall treat that rule as not satisfied, keep
  the entry queued and report the cause once.
- Where a rule is disabled in configuration, `fp` shall not evaluate it.
- `fp` shall evaluate rules without a model request. A split that needs a model
  is the one exception and shall be reported as a request.

### Iterations

- `fp` shall include in each loop iteration's prompt the configured `target` and
  `max`, and the current size of the working branch against its base.
- While the working branch is at or over `target`, `fp` shall instruct the
  iteration to finish its coherent unit and queue it, and not to start further
  tasks on that branch.
- When an iteration ends with its branch over `max` plus tolerance, `fp` shall
  record that it did, so size overruns are countable later.
- `fp` shall instruct iterations to queue pull requests through `fp` and not to
  open them with `gh`; and where an unattended iteration runs `gh pr create`, the
  unattended policy shall deny it with a message naming the queueing command.

### Listing

- When `fp -prs` is run, `fp` shall list queued entries and the author's open
  pull requests, each with its number or branch, title, state (`queued`, `held`,
  `waiting for slot`, `needs engineer` or `in review`), age and, for queued
  entries, the reason it waits.
- When `fp -prs` is run, `fp` shall make no change to the queue or any pull
  request.
- If `gh` cannot be reached, then `fp -prs` shall still list queued entries and
  say that review state is unavailable.
- When `fp -prs -raise` is run, `fp` shall evaluate the queue now and raise what
  the rules allow.

### State

- `fp` shall keep queue state in `.local/tools/fireplace/prs.json`, written
  atomically, with a version number.
- While GitHub reports a pull request as open or merged, `fp` shall treat
  GitHub as authoritative over the state file for that pull request.
- When several `fp` processes evaluate the queue at once, `fp` shall raise each
  entry at most once.
- If the state file is unreadable or has an unknown version, then `fp` shall
  leave it untouched, raise nothing and report its path.

### Configuration

- `fp` shall read the `prs` settings from the shared and project-local config,
  project-local winning, and shall use the stated defaults where absent.
- If a `prs` setting is invalid (negative size, a window whose end is not after
  its start, an unknown key), then `fp` shall refuse to start a loop and name the
  setting.
- `fp` shall document each setting, its default, the rule order, the state file
  and the queue entry format in `docs/standards/`.

### Guardrails

- The implementation shall add no dependency or service, shall use only `git` and
  `gh` as already used, and shall not read or store credentials.
- The implementation shall not relax the unattended policy or the safety
  baseline; the denial of `gh pr create` tightens it.
- The implementation shall not incur cost beyond the split request above.

### Out of scope

- Merging, approving or reviewing pull requests; managing other people's.
- Hosts other than GitHub.
- Editing `.local/agent/prompt.md` (the maintained-prompt milestone owns it); the
  loop's own prompt and the iteration prompt `fp` builds are in scope.

## Tasks

- [X] T1 — Establish how an iteration hands a finished branch to `fp` for queueing (command, branch and title conventions, stack bases), and what happens to the stack when entries wait, recorded as an [outcome](./outcomes/handoff.md).
- [X] T2 — `prs` configuration with defaults and validation, loaded from shared and local config.
- [X] T3 — Queue and state file: atomic writes, versioning, concurrent evaluators, and GitHub as authority for open and merged pull requests.
- [X] T4 — Hold window and open-limit rules with a controllable clock and `gh` stub, covering undeterminable input.
- [X] T5 — Size measurement and the split of an oversized branch into two functional pull requests, including the case where it cannot be split. Implemented in `internal/prs/size.go`: commit-boundary split only; `ErrNeedsModel` (single commit) is for T6 to report as a request.
- [X] T6 — Raising from the queue in stack order, and when evaluation runs (iteration end, `fp -prs -raise`). Implemented: `internal/prs/raise.go` (Raiser), `verify.go` (MakeVerifier), `loop.Engine.Raise` hook, `cmd/fireplace/prs.go`. Verified: loop hook test, ErrNeedsModel reported as a request. The `-queue` command from the handoff outcome is not yet built: T7 owns it.
- [X] T7 — Iteration prompt carries the limits and branch size, tells iterations to queue through `fp`, and records overruns; the policy denies `gh pr create` with a pointer. Implemented: `loop.Branch` in the request, `Record.Size/Overrun`, `prs.Git.Working`, `fp -prs -queue` (`cmd/fireplace/prs.go`), `forbiddenGH` in the policy, text in `communication/text/loop.md`.
- [X] T8 — Confirm or change the [recommendation](./outcomes/split-or-smaller.md) on splitting afterwards versus working in smaller steps, using what T5 and T7 show on real branches. Confirmed; see the outcome.
- [X] T9 — `fp -prs` listing queued and in-review pull requests. Implemented: `internal/prs/list.go` (read-only `List`, `GH.OpenPRs`), `listPRs` in `cmd/fireplace/prs.go`.
- [X] T10 — Documentation in `docs/standards/` of settings, rule order, state file and queue entry. Written: `docs/standards/pull-requests.md`.

## Outcomes

- [Split afterwards or smaller steps](./outcomes/split-or-smaller.md) — size history of the 16 stacked pull requests and the recommended mix of smaller iterations with a split backstop.
