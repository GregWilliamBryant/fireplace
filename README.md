# fireplace (fp)

> **Status:** pre-alpha. I use it, but expect issues. Not recommended for adoption yet. Please [report problems](https://github.com/GregWilliamBryant/fireplace/issues).

`fp` is a lightweight entry point to Claude Code that gives every repository the same vocabulary for design, specs, tasks and standards. It helps an engineer pick up a project with little context, see what is unfinished, and start or resume long-running agent work without thinking about the wrapper. Agent output is categorised, with the important events and any danger shown first.

`fp -specs` lists the specs in `.local/specs/` with their state, milestone and tasks done, unfinished ones first.

`fp -spec <name>` works on `.local/specs/<name>/spec.md` unattended, in up to 50 fresh sessions, until the spec is complete or your direction is needed. A header shows the task, its attempts and the time spent.

`fp -auto` runs every unfinished spec in turn, without asking: `In progress` first, then in roadmap order. A spec with an `**After:** name, name` line waits for those to be complete. It starts only in a git working tree with nothing uncommitted, and ends with what happened to each spec. `fp -auto -dry-run` shows the order without running anything.

Install with Go 1.26 or later:

```
go install github.com/GregWilliamBryant/fireplace/cmd/fp@latest
```

From a clone, run `make` to lint, build, test and install, or `make build` to build only. See [docs/project/design.md](docs/project/design.md) for the full story.

*Use at your own risk, with reasonable precautions of your own: provided as is, with no warranty and no guarantee that it is fit for any purpose.*
