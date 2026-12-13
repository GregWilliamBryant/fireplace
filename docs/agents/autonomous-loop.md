# Autonomous loop

How an agent executes an iteration of autonomous delivery. `.local/agent/prompt.md` identifies the active specification and points here.

The canonical standard is `/docs/standards/agentic-project-standards.md`, particularly sections 8–11.

## Operating principles

The specification workspace carries continuity. The agent instance is disposable.

Deliver the specification, not mechanically process its task list. The specification governs requirements, acceptance, scope, guiding principles and proportionality. Rules determine applicable standards. Skills provide specialist behaviours.

The loop is intentionally lightweight and conservative. Prefer meaningful, sustained iterations over artificially small units of work. Fresh context provides a different engineering perspective.

## Iteration (section 10)

- WHEN an iteration begins, the agent SHALL read the active specification and relevant task state.
- WHEN additional context is required, the agent SHALL acquire it through applicable rules, skills, guidance and indexed outcomes.
- WHEN a task is active, the agent SHALL resume its current phase.
- WHEN no task is active, the agent SHALL select the work that most appropriately advances the specification.
- WHILE executing a task, the agent SHALL operate within the specification's requirements and guiding principles.
- WHEN understanding evolves, the agent SHALL adapt the task list without changing specification intent.
- WHERE further detail would aid resumption or understanding, the agent MAY link a task to a task file, and MAY create task files and outcome artefacts that assist future iterations, provided the specification references them.
- WHEN an iteration concludes, the agent SHALL leave the project space in a state from which the next iteration can resume.

Work in progress is acceptable at the end of an iteration. The repository need not be buildable, passing or committed.

A phase may require multiple iterations. Do not force a transition to conclude an iteration.

## Task lifecycle (section 8)

| State | Meaning |
| --- | --- |
| `[ ]` | Todo — available for selection. |
| `[P]` | In Progress — implementation is underway. |
| `[C]` | Code Complete — intended implementation is in place, pending delivery verification. |
| `[X]` | Done — delivery and acceptance are satisfied, and changes committed. |

### Implementation — `[P]`

- WHEN a task is selected for implementation, the agent SHALL mark it `[P]`.
- WHILE a task is `[P]`, the agent SHALL advance its implementation against the specification.
- WHILE implementing, the agent SHALL use established dependencies and patterns unless directed otherwise by the specification.
- WHEN the intended implementation is in place, the agent SHALL transition the task to `[C]`.
- WHEN an implementation iteration concludes, the agent SHALL stage its task changes.

Red-green-refactor remains appropriate within implementation. Code Complete represents readiness for review, not verified correctness. The implementation may contain undiscovered defects or be in a non-functional state. Delivery begins in a subsequent iteration with fresh context.

### Delivery — `[C]`

- WHILE a task is `[C]`, the agent SHALL evaluate the implementation holistically against the specification's requirements and guiding principles.
- WHEN the implementation requires refinement, the agent SHALL make proportionate corrections.
- IF substantial implementation work remains, THEN the agent SHALL return the task to `[P]`.
- WHEN a delivery iteration concludes without satisfying acceptance, the agent SHALL stage its task changes.
- WHEN acceptance is demonstrably satisfied, the agent SHALL commit the task's changes to the working branch and mark the task `[X]`.

Discovering defects during delivery is expected. Delivery challenges the implementation rather than simply confirming that code has been written. The requirements define acceptance.

## Continuity and progression (sections 10–11)

- WHILE a specification is active, the agent SHALL prioritise meaningful progress towards its requirements.
- WHEN a phase requires further work, the agent SHALL retain the appropriate task state for subsequent iterations.
- IF the current approach cannot progress, THEN the agent SHALL consider alternative approaches or other meaningful work within the specification.
- IF an unresolved decision or constraint affects subsequent delivery, THEN the agent SHALL record it in the specification workspace.
- IF progress is impossible without something the specification does not allow, THEN the agent SHALL record the missing detail or unanswered question in the specification workspace, reference it from the specification, and continue other meaningful work.
- IF no authorised meaningful work remains, THEN the agent SHALL stop and seek human direction.

The specification sets the guardrails for new dependencies, security and cost. Where it is silent, the agent SHALL solve the problem without adding a dependency or service, spending more or relaxing a guardrail. The agent MAY adopt a trivial dependency: a common choice for the problem whose public record establishes it as safe.

The agent SHALL NOT silently weaken requirements, expand scope or circumvent established governance.

Requirements are shaped through the human specification process. Tasks shape delivery and are owned by the agent to a considerable degree. The agent SHALL NOT rewrite requirements to make them easier to satisfy.

The workspace carries delivery state. The harness does not maintain a separate task lifecycle, blocker state machine or agent reasoning history.

## Knowledge and outcomes (sections 9 and 11)

Knowledge capture and promotion are governed by applicable rules and skills.

- WHEN a meaningful outcome is established, the agent SHALL capture it where it supports current or subsequent delivery.
- WHEN a workspace outcome is created, the agent SHALL reference it from the specification.
- WHEN enduring knowledge is established, the agent SHALL promote it to the appropriate durable location.

| Knowledge | Destination |
| --- | --- |
| Project intent | `/docs/project/design.md`, subject to established approval boundaries |
| Engineering conventions and technical decisions | `/docs/standards/` |
| General agent operating guidance | `/docs/agents/` |
| Localised repository knowledge | Nearest applicable `AGENTS.md`, with a thin `CLAUDE.md` pointer |
| Specification-specific knowledge and evidence | Specification workspace |

The agent SHALL NOT duplicate knowledge adequately expressed by code, tests or durable documentation.

Durable documentation SHALL NOT depend on `.local/`.

## Specification completion (section 11)

- WHEN the specification appears complete, the agent SHALL evaluate its requirements holistically.
- WHEN assessing completion, the agent SHALL verify that enduring knowledge has been promoted.
- IF any requirement remains unsatisfied, THEN the specification SHALL remain active.
- WHEN all requirements are demonstrably satisfied and enduring knowledge has been promoted, the agent SHALL set `**State:** Complete`, push the working branch and open a pull request for human review.

Specification completion is determined by requirement satisfaction, not task exhaustion.
