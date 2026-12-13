# Agentic Project Standards

Foundation standards for agent workflows, projects, skills and resources. Other projects reference these standards rather than restating them.

Status: v0.7 — settles autonomy boundaries. Open to review and refinement.

---

## 1. Repository structure

Keep shared, durable project knowledge clearly separate from transient contributor execution state.

```
/
├── AGENTS.md
├── CLAUDE.md
├── docs/
│   ├── agents/
│   ├── standards/
│   └── project/
│       └── design.md
└── .local/
    ├── agent/
    │   └── prompt.md
    └── specs/
        └── [specification-name]/
            ├── spec.md
            ├── tasks/
            │   └── [task-name].md
            └── outcomes/
                └── [outcome-artefact]
```

These paths are established conventions, not illustrative alternatives.

| Location | Holds | Lifetime |
| --- | --- | --- |
| `/docs/project/` | Canonical, version-controlled project knowledge | Survives individual contributors, agents, sessions and repository clones |
| `/.local/agent/` | Loop entry points for external tooling. Holds `prompt.md`: transient, contributor-owned, disposable | Local workspace only; excluded from version control |
| `/.local/specs/` | Canonical location for local specification workspaces: transient, contributor-owned execution state | May persist across agent sessions, but is scoped to the local workspace and excluded from version control |

- `/docs/project/design.md` is the canonical source of project intent and direction.
- `/.local/specs/` is the canonical location for local specification workspaces.
- `/.local/agent/prompt.md` is the canonical entry point for autonomous execution. See section 10.
- Each specification owns an independent directory.
- Each specification workspace must contain `spec.md`.
- Each specification may contain `tasks/` and `outcomes/` directories where required. Do not introduce empty directories unnecessarily.
- The entire `/.local/` directory must be excluded from version control.
- Tasks belong to specification workspaces. There is no independent task management structure.
- Do not introduce competing structures for specifications, plans, research, results or execution state.

Documentation roles:

| Path | Role |
| --- | --- |
| `AGENTS.md` (root) | Concise, tool-neutral entry point for agents. Links onward rather than restating. |
| `CLAUDE.md` (root) | Thin pointer to `AGENTS.md`. Carries no unique content. |
| `AGENTS.md` / `CLAUDE.md` (nested) | Localised guidance for the directory they sit in. See below. |
| `/docs/agents/` | Longer agent-specific guidance, referenced from `AGENTS.md`. |
| `/docs/standards/` | Engineering standards, for humans and agents. |
| `/docs/project/` | Project design (`design.md`). |

Localised agent guidance:

- `AGENTS.md` and `CLAUDE.md` files are generated throughout the repository, in the directory they concern, whenever localised learning is established.
- They hold precise knowledge about that part of the repository, in preference to general learning or rules, which belong in the root files, `/docs/agents/` or `/docs/standards/`.
- A nested `CLAUDE.md` is a thin pointer to the `AGENTS.md` beside it. Content lives in `AGENTS.md`.
- Localised guidance is durable and version-controlled. It must not depend on transient local execution state.

Durable does not mean immutable. Project documentation is our current shared understanding and stays open to review, challenge and refinement.

## 2. Project design

`/docs/project/design.md` is a single document and the canonical source of project intent and direction. It is lightweight, stakeholder-friendly and accessible to both humans and agents.

It must contain these sections:

- **Context** — A stakeholder-friendly narrative covering the current circumstances, the problem or opportunity, the desired future state and why the change matters. Always one cohesive story, not separate problem and opportunity statements.
- **Goals** — The enduring outcomes the project intends to achieve.
- **Non-goals** — Outcomes deliberately excluded from the project's scope.
- **Guiding principles** — Project-specific principles that inform decisions and trade-offs, without duplicating general engineering standards.
- **Success statement** — A concise narrative describing the desired long-term state when the project succeeds.
- **Roadmap** — The naturally ordered list of milestones describing the anticipated evolution of the project. Each milestone is an entry in this section.

Do not introduce separate roadmap or milestone documents.

## 3. Roadmap milestones

A milestone is an item in the Roadmap section of `design.md`. The Roadmap is the container and the milestones are its entries. A milestone has no existence outside it.

Format:

```markdown
### MS 1 — [Name] — [State]

A concise executive statement capturing the intended
outcome and why it matters.
```

Supported states: **Todo**, **In progress**, **Complete**.

Standards:

- Express the intended outcome and its value in minimal text, preferably one or two sentences.
- Remain stakeholder-friendly and implementation-agnostic.
- Do not introduce milestone-level goals, non-goals, dependencies, acceptance criteria, implementation plans, estimates or contributor assignments.
- Ordering is the natural anticipated progression of the project, not mandatory sequencing or a formal dependency relationship.
- Contributors and agents are not required to construct or maintain mental dependency trees between milestones.
- Embrace opportunities to advance future milestones where appropriate.
- Milestones are continuously reviewable and may be refined, reordered, introduced, consolidated or removed as understanding evolves.
- Numbering is positional, not a permanent identifier.
- Completion is the realisation of the intended outcome, not the completion of individual specifications or tasks.

Milestones communicate direction, not specification.

## 4. Specification workspace

A specification workspace is the self-contained unit of autonomous delivery and persistent execution context. It lives at `/.local/specs/[specification-name]/`.

Example:

```
.local/specs/installer/
├── spec.md
├── tasks/
│   └── installer-cleanup.md
└── outcomes/
    ├── mac-vs-windows.md
    ├── filesystem-model.md
    ├── performance-baseline.csv
    └── prototype/
```

| Path | Status | Responsibility |
| --- | --- | --- |
| `spec.md` | Mandatory | The entry point and canonical source of specification intent, requirements, execution state and outcome discovery. |
| `tasks/` | Optional | Supporting execution documents for individual tasks where additional detail materially improves delivery or session continuity. |
| `outcomes/` | Optional | Artefacts capturing established knowledge, decisions, comparisons, designs, measurements, prototypes and verification evidence. |

The workspace must enable an agent to resume delivery without access to previous conversations.

## 5. Specification structure

Every `spec.md` follows this template:

```markdown
# Specification — [Name]

**State:** Todo | In progress | Complete

**Milestone:** [Milestone name](/docs/project/design.md#roadmap)

## Intent

A concise statement describing the intended change
and why it matters.

## Requirements

- The system shall...
- When..., the system shall...
- If..., then the system shall...

## Tasks

- [ ] T1 — Intended incremental outcome.
- [ ] T2 — Intended incremental outcome.
- [ ] T3 — [Intended incremental outcome](./tasks/task-name.md).

## Outcomes

- [Outcome name](./outcomes/example.md) — Description
  of the established knowledge or supporting artefact.
```

- A specification must reference the project milestone it contributes towards. Link to the Roadmap section (`/docs/project/design.md#roadmap`) and identify the milestone by name, not by number or state, so the link remains valid when milestone ordering or state changes. If a milestone is renamed, update the specifications that cite it.
- Multiple specifications may contribute towards a milestone. Completing a specification does not necessarily complete its milestone.
- The Outcomes section may initially be empty or indicate that no outcome artefacts have been established.
- Do not duplicate project-level goals, non-goals or guiding principles within specifications.
- Task markers and their meanings are defined in section 8.

## 6. Specification language

EARS (Easy Approach to Requirements Syntax) is the established foundation for specification requirements, not an optional alternative.

- Requirements must be expressed using appropriate EARS patterns.
- Requirements must be independently verifiable.
- Do not introduce separate acceptance criteria that duplicate requirements.
- Requirements collectively define the conditions under which the specification can be considered complete.
- Tasks are not required to map to individual requirements. The implementation approach considers the specification holistically.

## 7. Implementation approaches

Requirements establish obligations. An implementation approach is the agent's current understanding of how those obligations can most effectively be satisfied.

- Do not require a standalone implementation plan, technical design or approach document for every specification.
- An approach may be:
  - expressed through the specification's task decomposition;
  - elaborated within a supporting task file where additional execution context is necessary;
  - captured as an outcome artefact where it represents an established technical decision, design or reusable body of knowledge;
  - realised directly through implementation where additional documentation provides no value.
- For example, `outcomes/filesystem-model.md` may establish a technical approach that informs multiple subsequent tasks. Do not require that approach to be duplicated across task files or mapped to individual requirements.
- Implementation approaches are adaptive. Agents may reconsider and refine them as knowledge emerges, provided specification intent, requirements and established standards remain satisfied.
- Do not treat an approach as another set of immutable requirements.

## 8. Tasks

Tasks are maintained within `spec.md`. Each task must have:

- A stable, specification-scoped identifier.
- A concise, outcome-oriented statement.
- A lifecycle state, recorded as a marker.
- An optional link to a supporting task file.

Standards:

- Task identifiers establish identity, not priority, execution order or dependencies.
- Tasks describe meaningful incremental outcomes, not open-ended activities.
- Where analytical work is required, the task must establish knowledge, resolve uncertainty or produce an actionable outcome that advances specification delivery.
- Task files are optional. Do not create an independent file for every task.
- Task files have no prescribed template. Their content is whatever helps the next iteration resume or understand the task.
- The specification remains the canonical source of task state.

Task lifecycle:

| Marker | State | Meaning |
| --- | --- | --- |
| `[ ]` | Todo | Available for selection. |
| `[P]` | In progress | Implementation is underway. |
| `[C]` | Code complete | The intended implementation is in place, pending delivery verification. |
| `[X]` | Done | Delivery and acceptance are satisfied, and changes are committed. |

A task is written as `- [P] T2 — Intended incremental outcome.`

Implementation and delivery:

- A task passes through two phases: implementation (`[P]`) and delivery (`[C]`). A phase may take multiple iterations. Do not force a transition to conclude an iteration.
- When a task is selected for implementation, the agent marks it `[P]`. When the intended implementation is in place, the agent marks it `[C]`.
- Code complete means ready for review, not verified correct. The implementation may contain undiscovered defects or be in a non-functional state.
- Delivery begins in a subsequent iteration with fresh context. It evaluates the implementation holistically against the specification's requirements and guiding principles. It challenges the implementation rather than confirming that code has been written.
- Where the implementation needs refinement, make proportionate corrections. If substantial implementation work remains, return the task to `[P]`.
- A task is `[X]` only when acceptance is demonstrably satisfied, and the task's changes are committed to the working branch. The specification's requirements define acceptance.
- At the end of an iteration that does not complete the task, stage the task's changes.
- Committing to the working branch is within the specification's autonomy. Pushing the working branch is governed by section 11.

Prefer:

- Establish platform-specific installation constraints.
- Establish a reproducible performance baseline.
- Determine an appropriate filesystem change model.

Avoid:

- Investigate operating systems.
- Research performance.
- Explore filesystem options.

## 9. Outcome artefacts

Outcome artefacts are persistent, specification-scoped execution knowledge that can be consumed by subsequent tasks, agents and autonomous loop iterations.

They may take any appropriate format:

```
outcomes/
├── mac-vs-windows.md
├── architecture.svg
├── benchmark.csv
├── compatibility.json
├── verification.md
└── prototype/
```

- Do not impose a universal Markdown template or consolidate all outcomes into a single `outcomes.md`.
- Outcome artefacts must capture actionable knowledge rather than chronological accounts of activity.
- Maintain a lightweight index within `spec.md` linking to available outcome artefacts and describing their relevance.
- Agents use the index to discover and selectively consume relevant context. Do not require agents to load every outcome artefact for every task.
- Do not require a one-to-one relationship between requirements, tasks and outcome artefacts.
- Where an outcome is adequately expressed through implementation, tests or durable documentation, do not duplicate it unnecessarily.

## 10. Autonomous execution

The specification workspace is the entry point for autonomous execution. An autonomous loop is instructed to deliver the active specification, rather than mechanically process its task list.

External tooling starts each iteration by invoking `/.local/agent/prompt.md`. The prompt:

- names the active specification by path;
- instructs the agent to deliver that specification following this section, without restating these standards;
- ends with the promotion check described in section 11.

The prompt is a thin, disposable pointer. It holds no knowledge that is not in the active `spec.md` or in durable documentation. Only one specification is active at a time. Whoever activates a specification updates the prompt to name it.

Each iteration should:

1. Read the active `spec.md` and the relevant task state.
2. Acquire further context as required through applicable rules, skills, guidance and indexed outcomes.
3. Resume the active task's current phase. If no task is active, select the work that most appropriately advances the specification.
4. Advance the task: implement towards `[C]`, or deliver towards `[X]` as described in section 8.
5. Adapt the task list as understanding evolves, without changing specification intent.
6. Capture meaningful outcomes and promote enduring knowledge as described in section 11.
7. Leave the project space in a state from which the next iteration can resume.
8. Determine whether the specification requirements are demonstrably satisfied and enduring knowledge has been promoted. If so, set the specification state to Complete.

Standards:

- Agents may undertake tasks in the order they determine to be most appropriate. Task ordering is guidance, not an execution constraint.
- Agents may introduce, refine, reorder, consolidate, split or remove tasks as understanding evolves.
- Agents may link a task to a task file, and create task files and outcome artefacts that assist future iterations, where further detail aids resumption or understanding that was not previously needed. The specification must reference each one.
- Do not require one task per iteration.
- Each iteration must leave the project space in a state from which the next iteration can resume. Work in progress is acceptable. The repository need not be buildable, passing or committed.
- The agent instance is disposable. The specification workspace retains continuity.
- While a specification is active, prioritise meaningful progress towards its requirements. Prefer meaningful, sustained iterations over artificially small units of work.
- If the current approach cannot progress, consider alternative approaches or other meaningful work within the specification.
- Record any unresolved decision or constraint that affects subsequent delivery in the specification workspace.
- If no authorised meaningful work remains, stop and seek human direction.
- The specification workspace carries delivery state. Do not maintain a separate task lifecycle, blocker state machine or agent reasoning history outside it.

## 11. Completion and autonomy boundaries

- Specification completion is determined by demonstrable requirement satisfaction, not exhaustion of the task list.
- Agents are empowered to make routine engineering decisions, execute tests, validate outcomes and adapt their approach autonomously.
- Human intervention is exceptional and reserved for genuine blockers, material changes to agreed intent or requirements, and decisions exceeding authorised boundaries.
- Agents must not silently weaken requirements or modify specification intent to accommodate implementation difficulties.
- Specification intent and requirements are shaped through the human specification process and remain primarily human-owned. Tasks shape delivery and are owned by the agent to a considerable degree. An agent adapts tasks freely but does not rewrite requirements to make them easier to satisfy.
- Authorised boundaries: everything inside the specification's scope is autonomous, except that an agent must obtain human approval to:
  - change specification intent or requirements;
  - edit `design.md` goals, non-goals or milestones, other than updating a milestone's state;
  - take actions outside the repository or that are irreversible, such as merging, pushing to the default branch, publishing or deleting data.
- Pushing the working branch and opening a pull request are within the specification's autonomy. On completing a specification, the agent pushes the working branch and opens a pull request for human review.
- The specification sets the guardrails for new external dependencies and services, for security and credential changes, and for cost. It states them explicitly or sets criteria. Specification authors should answer these questions up front, through guiding principles or explicitly.
- Where the specification is silent, the agent solves the problem without adding a dependency or service, spending more or relaxing a guardrail.
- A trivial dependency needs no approval. A dependency is trivial when it is a common choice for the problem, such as YAML parsing or DOM traversal, and its public record establishes it as safe: wide adoption, an active release history, a good ratio of reported vulnerabilities to corrections, and no unresolved advisories in a public vulnerability database.
- If progress is impossible without something the specification does not allow, record the missing detail or unanswered question in the specification workspace, reference it from the specification, and continue other meaningful work. Stop only when no authorised work remains.
- Neither the specification nor the approach has to be right first time. Pull request review is where feedback happens, shaping both the system and how it is built.
- Enduring knowledge must be promoted into the appropriate durable documentation rather than retained solely within a specification workspace.
- Promote knowledge as soon as it is established, and check again before declaring the specification complete. Promote by kind:
  - changes to project intent go to `/docs/project/design.md`;
  - engineering conventions and technical decisions go to `/docs/standards/`;
  - general agent operating guidance goes to `/docs/agents/`;
  - precise knowledge about one part of the repository goes to the nearest `AGENTS.md` (with its `CLAUDE.md` pointer) in that directory;
  - knowledge that fits none of these stays in the workspace.
- Local execution state may reference durable project documentation. Durable project documentation must never depend on transient local execution state.
- It must be possible to discard the entire `.local/` directory, including `/.local/agent/prompt.md`, without losing canonical project knowledge.

## 12. Guiding intent

A contributor or agent should be able to establish the project's purpose, boundaries, ambitions, progress and future direction by reading a single project design document.

Express intent at progressively narrower levels of scope:

**Project design → Roadmap → Milestone → Specification → Task → Implementation**

Introduce detail only where it provides value.

A repository retains the knowledge required to continue the project, not the working state of every contributor who has worked on it.

## 13. Applying these standards

- Integrate these principles with existing repository and agent contribution standards rather than treating them as an independent framework.
- Preserve the distinction between human-and-agent-friendly documentation and concise agent-specific guidance, and maintain cross-references between them.
- Do not introduce additional documentation structures or process ceremony without establishing their value.
