# Governing Claude's permissions over stream-json

How `fp` makes the final decision on tool calls in unattended runs. Verified against
Claude Code 2.1.346; `--permission-prompt-tool stdio` and the control messages are
not listed in `claude --help`, so re-verify them when raising the supported version.

## Protocol

All messages are JSON lines on the same stdin and stdout as the conversation.

| Direction | Message |
| --- | --- |
| to Claude | `control_request` with `subtype: initialize` and `hooks.PreToolUse[{matcher, timeout, onFailure, hookCallbackIds}]`; sent before the first user turn |
| from Claude | `control_request` with `subtype: hook_callback`: `input.tool_name`, `input.tool_input`, `input.cwd`, `input.tool_use_id`, and `input.agent_id` for sub-agent calls |
| from Claude | `control_request` with `subtype: can_use_tool`: `tool_name`, `input`, `tool_use_id`, `agent_id` |
| to Claude | `control_response`: `{subtype: success, request_id, response}` |
| from Claude | `control_cancel_request` when it stops waiting |

A hook response is `{hookSpecificOutput: {hookEventName: "PreToolUse",
permissionDecision: "allow"|"deny", permissionDecisionReason}}`. A `can_use_tool`
response is `{behavior: "allow", updatedInput}` or `{behavior: "deny", message}`.

## What reaches the host

- `--permission-prompts host` alone sends nothing: without `--permission-prompt-tool
  stdio`, calls that would prompt are denied.
- `can_use_tool` is sent only for calls that would prompt. Allow rules, the
  permission mode and built-in read-only approval (`echo`, reading in the working
  directory) decide first.
- A PreToolUse hook registered by `initialize` is called for **every** tool call,
  including sub-agent calls. It needs no shell and no `jq`.
- Deny rules apply even when the hook allows.
- A hook allow skips the prompt, except for protected paths such as
  `.claude/settings*.json`, which still send `can_use_tool`.
- `ask` rules passed with `--settings` send `can_use_tool` even for calls that allow
  rules or read-only approval would pass, and name the matched rule.
- `disableAllHooks` in project settings does not disable hooks registered by the host.

## Failure behaviour

| Hook outcome | Without `onFailure` | With `onFailure: "block"` |
| --- | --- | --- |
| Error or invalid reply | treated as empty: **the call proceeds** to normal permissions | blocked |
| No reply before `timeout` (seconds) | blocked | blocked |

## Settings

- `--setting-sources project` keeps user-level and local allow rules out. It also
  drops the user's `CLAUDE.md`, skills, `model` and `env`, so values that are not
  permissions must be carried over through `--settings`.
- Allow rules in an untrusted workspace are ignored.
- `CLAUDE_CODE_MAX_SUBAGENT_SPAWN_DEPTH=1` removes the Agent tool from sub-agents.
