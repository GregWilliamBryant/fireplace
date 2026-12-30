# fireplace (fp)

> **Status:** pre-alpha. I use it, but expect issues. Not recommended for adoption yet. Please [report problems](https://github.com/GregWilliamBryant/fireplace/issues).

`fp` is a lightweight entry point to Claude Code that gives every repository the same vocabulary for design, specs, tasks and standards. It helps an engineer pick up a project with little context, see what is unfinished, and start or resume long-running agent work without thinking about the wrapper. Agent output is categorised, with the important events and any danger shown first.

## Install

You need:

- Go 1.26 or later.
- The [Claude Code](https://docs.claude.com/en/docs/claude-code/overview) CLI (`claude`), signed in.
- `git`, and for the pull request features the GitHub CLI (`gh`), signed in.

```
go install github.com/GregWilliamBryant/fireplace/cmd/fp@latest
```

This puts `fp` in `$(go env GOBIN)`, or `$(go env GOPATH)/bin` if that is unset. Make sure that folder is on your `PATH`.

## Getting started

In the repository you want to work on:

```
fp init     # write the local config, add the safety baseline and check claude
fp          # chat with Claude
```

## Commands

| Command | What it does |
| --- | --- |
| `fp` | Chat interactively. |
| `fp "message"` | Send one message and exit (unattended). |
| `fp init` | Prepare this folder. |
| `fp test` | Check that `claude` is available. |
| `fp -specs` | List specs with state, milestone and tasks done, unfinished first. |
| `fp -spec <name>` | Work on one spec unattended. |
| `fp -auto` | Run every unfinished spec in turn. `-dry-run` shows the order only. |
| `fp -detail` | Browse the context and cache use of recorded iterations. |
| `fp -prs` | List queued and open pull requests. |
| `fp -prs -raise` | Raise queued pull requests, as the queue rules allow. |
| `fp -prs -queue -title <t> -spec <name>` | Queue the current branch. |

In an interactive session, `/help` lists the slash commands and `/specs` lets you pick a spec and start it.

Run `fp -h` for every flag.

## Specs

A spec lives at `.local/specs/<name>/spec.md`.

`fp -spec <name>` works on it in up to 50 fresh sessions (`-iterations` changes this), until the spec is complete or your direction is needed. A header shows the task, its attempts and the time spent.

`fp -auto` runs `In progress` specs first, then in roadmap order, without asking. A spec with an `**After:** name, name` line waits for those to be complete. It starts only in a git working tree with nothing uncommitted, and ends with what happened to each spec.

## Pull requests

In unattended runs `fp` checks, reviews and queues finished branches, then raises them as pull requests. It never merges or force-pushes. The checks run `make lint build test`; in a repository without those targets, set `prs.review.enabled` to `false`.

By default nothing is raised between 09:00 and 17:30, or while you have 3 or more pull requests open. See [pull request queue](docs/standards/pull-requests.md) for the rules and settings.

## Safety

`fp init` adds deny rules and a hook to the repository's `.claude/` folder, which block dangerous actions such as force pushes and reading credential files. Unattended runs are restricted further, including to writes inside the repository.

These checks read what a command says it will do. They are not a sandbox. See [safety baseline](docs/standards/safety-baseline.md) and [unattended policy](docs/standards/unattended-policy.md).

## Configuration

Settings are read from `~/.config/tools/fireplace/config.json`, overridden by `.local/tools/fireplace/config-local.json` in the repository. Missing settings use the defaults.

## Development

From a clone, `make` runs lint, build and test, then installs `fp`. `make build` only builds. See the [design](docs/project/design.md) for where the project is going.

*Use at your own risk, with reasonable precautions of your own: provided as is, with no warranty and no guarantee that it is fit for any purpose.*
