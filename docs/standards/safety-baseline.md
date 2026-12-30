# Safety baseline

What `fp` denies to any session, attended or not. The unattended policy
([unattended-policy.md](unattended-policy.md)) applies the same checks before its
own stricter limits, so the two cannot disagree. The command and path lists are
in `internal/policy/baseline.go`.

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
  `doas`, `mkfs`, `dd` to a device, writing to a disk device, and
  `chmod -R 777`.
- Destroying shared cloud resources or printing stored keys: `aws s3 rb`,
  `aws cloudformation delete-stack`, `aws iam delete-*`, `aws configure get`,
  `cdk destroy`, deleting the `kube-system` namespace or everything in every
  namespace.
- Privileged containers, mounting the file system root into one, and pruning
  data volumes (`docker` and `podman`). Deployments are not denied; a project
  that wants that can add it to `fp-guard.json`.
- Running a download unread: piped into a shell, or given to a shell, `source`
  or `eval` as its program, as in `bash <(curl …)` or `sh -c "$(curl …)"`.
- Anything these checks deny, when a shell reads it from a here document or here
  string. A here document given to another program is data and is not checked.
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
- The same hook on `PreSkillShellCommand`, because a command that a skill injects
  is not a tool call. It needs Claude Code 2.1.332; earlier versions warn about
  the unknown event when an interactive session starts, and ignore it.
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

The hook deliberately does not set `"onFailure": "block"` (Claude Code 2.1.295).
`settings.json` is committed, so anybody without `fp` installed would have every
tool call blocked. A project that wants to fail closed can add it to the entries;
`fp init` leaves it in place.

The hook adds each refusal to the danger log in `~/.config/tools/fireplace/dangers/`.
If that fails, the call is still denied and the reply carries a `systemMessage`
saying so. In an unattended session, marked by `FIREPLACE_GOVERNED`, `fp`'s gate
records tool calls, so the hook records only skill commands and calls it could
not check.

`fp` shows a hook refusal as danger. It recognises the `fp baseline:` marker on
the first line of a failed tool result. How Claude words that result, and whether
the hook behaves as described in a live session, have not yet been verified
against a running `claude`.

The Claude form of the baseline is generated in `internal/claude/baseline.go`
from the agent-neutral lists, so another agent would need only its own adapter.

## Limits

The same limits as the unattended policy apply: it judges the text of a call. It
does not see through scripts, git aliases, a push configured to go to a
differently named upstream branch, text piped into a shell from anything but a
download, variables whose value is unknown, or PowerShell syntax.

## Sources

The hook behaviour is documented at <https://code.claude.com/docs/en/hooks>.

[edjchapman/claude-code-config](https://github.com/edjchapman/claude-code-config),
MIT licence. Adopted from it, rewritten in Go: deny rules from its
`settings-templates/` (base, AWS, Docker, Kubernetes); the disk-device,
`chmod -R 777` and shell-fed here document cases of
`scripts/hooks/dangerous-cmd-check.sh`; and running the check on
`PreSkillShellCommand`.

Not adopted:

- Its `Bash(rm -rf /*)` rules, which also deny deleting any directory given by an
  absolute path. The deletion check covers root, home and system directories.
- `dd if=`, narrowed here to writing a device.
- Fork bomb and `mv /` patterns: an agent is very unlikely to type either.
- `aws cloudformation deploy` and `cdk deploy`: ordinary work in a project that
  deploys. `helm uninstall --all`: not a Helm option.
- `ask` rules for `env` and `printenv`: the baseline only denies.
- `onFailure: "block"`, for the reason above.
- Its Go template has only allow rules, and the baseline allows nothing.
- Hooks for formatting, notifications, status line, stop checks, compaction and
  usage review, and the advice to prefer file tools over the shell. They serve
  that repository's workflow, not safety, and are shell scripts.

The licence requires its notice to accompany copies or substantial portions:

> MIT License
>
> Copyright (c) 2025 Edward Chapman
>
> Permission is hereby granted, free of charge, to any person obtaining a copy
> of this software and associated documentation files (the "Software"), to deal
> in the Software without restriction, including without limitation the rights
> to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
> copies of the Software, and to permit persons to whom the Software is
> furnished to do so, subject to the following conditions:
>
> The above copyright notice and this permission notice shall be included in all
> copies or substantial portions of the Software.
>
> THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
> IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
> FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
> AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
> LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
> OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
> SOFTWARE.

The first version of the checks also drew on the command names and file locations
in [trailofbits/claude-code-config](https://github.com/trailofbits/claude-code-config).
No text or code was copied from it, and its licence has not been verified, so
verify it before copying any of its files.
