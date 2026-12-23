# Danger log

Every tool call `fp` denies, across projects and sessions, kept for later
analysis. It stays on the machine, readable by its owner only. The writer is
`internal/danger`.

## Layout

Under `~/.config/tools/fireplace/dangers/` (the user configuration directory):

| Path | Holds |
| --- | --- |
| `index.jsonl` | One line per danger, all projects. Small; read it whole. |
| `sessions/<session>/<id>.json` | The detail of one danger. |
| `sessions/<session>/checks.jsonl` | One line per call checked, denied or not. |

`<session>` is Claude's session id with anything but ASCII letters, digits, `-`
and `_` replaced by `_`, cut at 128 characters; `unknown` if there was none.

## Index line

| Field | Meaning |
| --- | --- |
| `id` | Time and random suffix; names the detail record. |
| `time` | UTC, RFC 3339. |
| `project` | Repository root. |
| `session` | Claude's session id. |
| `mode` | `unattended` or `attended`. |
| `tool` | Tool name; empty if the request could not be read. |
| `risk` | `critical`: destruction, credential access or a change to what governs the agent. `high`: an identified action outside what the run is permitted. `low`: the effect could not be determined. |
| `rule` | Stable identifier of the check that denied; listed with its risk in `internal/policy/rules.go`. |
| `summary` | Tool, rule and the first word of the command or the path; at most 200 characters. |
| `detail` | Path of the detail record, relative to the `dangers` directory. |
| `spec`, `iteration`, `task` | Present for a denial in a spec loop. |

## Detail record

| Field | Meaning |
| --- | --- |
| `id` | The index line's `id`. |
| `input` | The tool input as received, as a JSON string. |
| `message` | The whole denial message. |
| `cwd` | Working directory. |
| `transcript` | Claude's transcript file, if Claude supplied it. |
| `call_id` | The tool use id; search the transcript for it to find the call and what led to it. |
| `truncated` | `true` if `input` or `message` was cut to keep the record within 1 MiB. |

## Analysis

- Count by `project`, `session`, `risk`, `rule`, `spec` or `time` from the index
  alone. Open details only to investigate particular dangers.
- A session's rate is its index lines over the lines of its `checks.jsonl`
  (`time`, `project`, `session`, `mode`). Sessions with no dangers have only the
  latter, so include them in rates across sessions.
- To go from a line to its call: read `detail`, then look for `call_id` in
  `transcript`. Claude may since have deleted the transcript.
- A `rule` that recurs points at a policy rule, denial message or prompt to
  improve.

## Limits

- Recording never changes a decision. A failure is reported (once per `fp` run,
  or in the hook's reply for each denied call) and that record is missing, so
  counts can be low. A failed count on an allowed call in the hook is silent.
- A summary can carry a path or a program name. Inputs and messages, which may
  hold secrets, are only in detail records.
- Nothing is rotated or removed.
- `.local/tools/fireplace/decisions.jsonl` in each project is a separate log of
  unattended decisions, allowed ones included.
