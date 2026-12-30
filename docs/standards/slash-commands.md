# Slash commands

An interactive `fp` session on a terminal treats a line starting with `/` as a
command and never sends it to Claude. It is not a command when output is not a
terminal, when the session is not interactive (a message argument), or while
Claude is working.

## Framework (`internal/presentation/commands.go`)

- `registry()` is the one place commands are registered: a `command` with a
  `name` (lower case, no slash), a one-line `description` and a `run` handler
  `func(m model, args string) (model, tea.Cmd, error)`. Adding an entry is all
  the prompt needs to recognise it, and `/help` lists it.
- Matching is by name alone, ignoring case. The text after the name is `args`.
- An unknown `/word` shows the registered commands and is not sent to Claude.
- A handler error is shown as a failed note (`/name failed: …`); the session
  continues. Handlers add lines with `m.note`.
- A command shows its own view by setting `m.over` to an `overlay`: it takes the
  keys and draws everything under the header until `update` returns nil.
- To run something that needs the whole terminal, return `m.start`-style
  `tea.Exec` with a `handOver`; the prompt returns when it ends.

## `/specs`

Lists the specs in `.local/specs` in groups `Todo`, `In progress`, `Complete`
(plus `Other state` and `Unreadable` when present), each under a divider naming
the group and its count, ordered by name. Rows match `fp -specs`. No model
request is made and no spec file changes.

| Key | Action |
| --- | --- |
| `↑` / `↓` | move between specs (unreadable ones are skipped) |
| `Enter` | start the spec, as `fp -spec <name>` (same validation and refusals, same loop display) |
| `Esc` | back to the prompt, conversation unchanged |

When the run ends the prompt returns with a note of how it ended. Ctrl-C during
a run interrupts `fp` as it does for `fp -spec`.
