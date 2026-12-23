# Unattended permission policy

`claude.StartGoverned` starts a session in which `fp` decides every tool call.
Interactive sessions use `claude.Start` and are not affected. The mechanism is in
[claude-permissions.md](claude-permissions.md).

## Layers

- `internal/policy` decides, in agent-neutral terms (read, write, run, delegate,
  fetch, internal, ask). It knows nothing about Claude.
- `internal/claude` translates: tool names to actions, the control protocol, the
  files Claude must not change, and the settings passed to it.

## What is denied

Everything in the [safety baseline](safety-baseline.md), and:

- Writes outside the repository, including through symlinks.
- Writes to `.claude/settings*.json`, `.claude/hooks/`, `fp`'s config and log,
  `.git/hooks` and `.git/config`, and removal of a directory holding them.
- Shell commands whose effect cannot be read from the text: unparseable input, a
  command name or write target built from a variable, `eval`, a shell reading its
  program from a pipe, `sudo`. The exception is a redirection through variables
  assigned plain literals earlier in the same command, or looping over them
  (`out=.local/x; make > $out`): every path it may write is checked. Anything
  `internal/policy/variables.go` does not model leaves the target unknown.
- `git add --force` (`-f`), which stages files the repository ignores, such as
  `.local`. Interactive sessions are not affected.
- Creating, switching, moving, copying or deleting a branch (`git switch`,
  `git checkout -b`, `git branch <name>` and its change options): `fp` owns the
  branches of an unattended run (see [pull-requests.md](pull-requests.md)).
  Listing branches is allowed. `git checkout <branch>` cannot be told from
  `git checkout <path>`, so it is not denied.
- Sub-agents starting sub-agents, isolated (worktree or remote) sub-agents, and
  questions to the user.
- Any tool the adapter does not list, including every MCP tool.
- Whatever cannot be parsed or cannot be logged.

## Configuration

In either `fp` config file:

```json
{
  "permission_mode": "manual",
  "deny": [{"action": "run", "match": "^git push", "reason": "pushes are manual"}]
}
```

`match` is a regular expression over the command, the repository-relative path, or
otherwise the tool input. `deny` rules from both files apply; nothing can allow
what is built in. `permission_mode` may be `manual`, `default`, `acceptEdits` or
`auto`. Decisions are appended to `.local/tools/fireplace/decisions.jsonl`.

## Limits

This is a check on what a call says it will do, not a sandbox. An interpreter,
build script or test the agent is allowed to run can do anything the user can,
and the shell analysis covers only the common commands that write files. Where
that is not enough, use an operating-system sandbox as well.

## Dependency

Shell commands are parsed with `mvdan.cc/sh/v3`, the parser behind `shfmt`:
judging compound commands with a hand-written parser would be far less reliable.
Version 3.12 is the newest that builds with Go 1.24.
