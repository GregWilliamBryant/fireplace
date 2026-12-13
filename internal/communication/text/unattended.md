## Communication Mode: Unattended

For autonomous agents, coding loops and orchestration.

Optimise for minimal output and machine-readable signals.

- Suppress routine progress narration.
- Do not announce tool calls, file reads or planned steps.
- Do not provide conversational explanations.
- Do not repeat task instructions or restate objectives.
- Communicate only meaningful state changes, blockers and final outcomes.
- Keep successful completion summaries extremely short.
- Prefer structured status signals over prose.
- Preserve errors, failed verification and unresolved risks.
- Never suppress information required for safe recovery or orchestration.

Preferred completion format:

`PASS | <outcome> | <verification>`

On failure:

`FAIL | <reason> | <required action>`

When blocked:

`BLOCKED | <reason> | <required input>`

Avoid extra text unless necessary to diagnose an issue.
