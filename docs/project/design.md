# fireplace (fp) — design

## Context
Engineers run several projects at once, and mental context cannot track them all. Resuming important work is slow, specs get reinvented, unstarted specs go unnoticed, and each repo ends up with its own way of managing loops and tasks. Long-running agent output is a wall of text where it is hard to see what matters or whether the agent is operating safely.

`fp` is a lightweight entry point to Claude Code (and later other agents) that applies one vocabulary for design, specs, tasks and standards, the agentic project standards, to every repo. It catches the engineer concisely, keeps them on track and supports delivery of the design: planning specs, starting automation on planned ones, and feeding learning back into the design. Skills that run alongside it maintain the repo to the standard.

## Goals
- One entry point and vocabulary for starting, continuing and resuming long-running work across projects.
- Orient an engineer in a project with little context: where it stands, what is unfinished, the next high-value milestone.
- Surface existing unfinished and unstarted specs before new ones are planned, and resume them.
- Support planning a spec for an unplanned milestone, starting automation on planned specs, and feeding learning back into the design.
- Categorise all agent output in a consistent hierarchy, with colour-coded, collapsible rollups of key events.
- Make danger visible at a glance.  *(inferred)*
- Choose the model or agent per iteration or task, and wrap agents other than Claude.
- Stay lightweight in execution and in code.
- Run on Windows, Linux and macOS; install with `make install`.

## Non-goals
- Replacing the Claude CLI or recreating its functionality.
- Prescribing how code or standards are delivered.
- Maintaining repo structure itself; the skills do that.  *(inferred)*
- Carrying work between machines. A new clone or machine is a different actor; the design and milestones are authoritative.
- A GUI.  *(inferred)*

## Guiding principles
- The engineer should not have to think about the wrapper; it exposes the value the repo holds and gets out of the way.
- Project state lives in the repo, not in `fp`.  *(inferred)*
- Same vocabulary everywhere: repos, tasks and agents.
- Categorise everything the agent returns, in a consistent hierarchy: summary first, detail on demand.
- Safety is a first-class category.  *(inferred)*
- Keep the agent swappable.  *(inferred)*

## Success statement
An engineer manages many projects with the same vocabulary for specs, tasks, design and standards, and starts, continues or resumes long-running work without thinking about the wrapper. They pick up a project with little context, see where it stands, take the next high-value challenge, plan its spec and resume it, or find unfinished specs on their machine and resume them. Failure is each repo, task or list having its own format for managing loops.

## Roadmap

### MS 1 — Long-running sessions with short-form calls — Todo
A back-and-forth conversation in a single context, in auto mode. Model and session name are parameters, so one short command starts or resumes a named session.

### MS 2 — Spec discovery and agentic loops — In progress
`fp` lists specs with their state, highlights unfinished ones, and starts or resumes the one you choose, so an unattended loop is one command away.

### MS 3 — Maintained loop prompt — Todo
`fp` creates the loop's entry prompt in the repo, understands the canonical prompt from the standards, and makes it easy to maintain, so every later spec run uses it.

### MS 4 — Project orientation and spec planning — Todo
A lightweight mode shows where a project stands, picks the next milestone, avoids duplicate specs, plans a new spec, and feeds learning back into the design.

### MS 5 — Categorised, colour-coded rollups with danger signalling — Todo
Agent output is categorised in a consistent hierarchy with collapsed summaries, and dangerous activity stands out at a glance.

### MS 6 — Per-iteration model selection — Todo
`fp` decides which model runs each loop iteration or task.

### MS 7 — Multi-agent support — Todo
`fp` wraps agents other than Claude, such as opencode, behind the same entry point and feedback.
