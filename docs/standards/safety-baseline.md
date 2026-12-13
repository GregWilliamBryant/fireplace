# Safety baseline

What `fp` denies to any session, attended or not. The unattended policy
([unattended-policy.md](unattended-policy.md)) applies the same checks before its
own stricter limits, so the two cannot disagree. The lists are data in
`internal/policy/baseline.go`.

## Checks

The baseline denies only what it can positively identify from the call, and
never allows anything: whatever it does not deny goes on to the agent's own
permission system.

- Recursive deletion (`rm -r`, `find -delete`) of the file system root, the home
  directory, a directory holding the home directory or repository, or a system
  directory or its immediate child. Ordinary directories are not affected.
- Pushing to `main` or `master`, including a push that names no branch while one
  of them is checked out, and pushing every branch.
- Force pushing (`--force-with-lease` is allowed), `git reset --hard`, `sudo`,
  `doas`, `mkfs`, `dd` to a device.
- Running a download unread: piped into a shell, or given to a shell, `source`
  or `eval` as its program, as in `bash <(curl …)` or `sh -c "$(curl …)"`.
- Reading or changing credential files (`~/.ssh`, `~/.aws`, `~/.gnupg`,
  `~/.kube`, `~/.config/gh`, `~/.git-credentials`, `~/.netrc`, `~/.npmrc`,
  `~/.docker/config.json`). From the shell this covers redirection and the
  common commands that read, copy, write or remove a named file, and the files
  `curl` and `wget` are told to send or write.
- Shell commands that cannot be parsed.

## In a plain Claude session

`fp init` adds to the project in the working directory:

- `permissions.deny` rules in `.claude/settings.json`, for what Claude's rule
  language can express precisely.
- A `PreToolUse` hook for every tool, `fp hook`, which applies all the checks.
- `.claude/hooks/fp-guard.json`, the project's own denials, in the form of the
  `deny` setting in [unattended-policy.md](unattended-policy.md). The hook and
  unattended runs both apply them. An invalid file denies everything until fixed.

Existing settings are kept: missing entries are appended, an existing hook file is
left alone, and nothing is written when the baseline is already in place. A
rewritten `settings.json` has its keys sorted.

The hook command is just `fp hook`, so it runs in `sh`, Git Bash and PowerShell
with no other tools, and it replies in JSON rather than by exit status. It only
denies, never allows. If `fp` is not on `PATH` the hook fails without blocking
and only the deny rules apply.

`fp` shows a hook refusal as danger. It recognises the `fp baseline:` marker on
the first line of a failed tool result. How Claude words that result, and whether
the hook behaves as described in a live session, have not yet been verified
against a running `claude`.

The Claude form of the baseline is generated in `internal/claude/baseline.go`
from the agent-neutral lists, so another agent would need only its own adapter.

## Limits

The same limits as the unattended policy apply: it judges the text of a call. It
does not see through scripts, git aliases, a push configured to go to a
differently named upstream branch, variables whose value is unknown, or
PowerShell syntax.

## Sources

The choice of what to deny draws on the deny rules and Bash hooks described by
[trailofbits/claude-code-config](https://github.com/trailofbits/claude-code-config).
Only command names and file locations were taken; no text or code was copied.
That repository's licence has not been verified, so verify it before copying any
of its files.
