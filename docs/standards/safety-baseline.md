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
  `doas`, `mkfs`, `dd` to a device, and piping a download into a shell.
- Reading or changing credential files (`~/.ssh`, `~/.aws`, `~/.gnupg`,
  `~/.kube`, `~/.config/gh`, `~/.git-credentials`, `~/.netrc`, `~/.npmrc`,
  `~/.docker/config.json`).
- Shell commands that cannot be parsed.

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
