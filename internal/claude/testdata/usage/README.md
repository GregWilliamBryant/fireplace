# Usage fixtures

Output of Claude Code 2.1.351, cut down to the messages and fields that matter
for usage limits, with identifiers, paths and account statistics removed.

| File | Captured from |
| --- | --- |
| `get-usage.jsonl` | `get_usage` on a Pro subscription |
| `get-usage-logged-out.jsonl` | `get_usage` with an empty config directory |
| `session-allowed.jsonl` | a real one-turn session |
| `session-five-hour-limit.jsonl` | a session refused at the 5-hour limit |
| `session-weekly-limit.jsonl` | a session refused at the weekly limit |
| `session-cut-off.jsonl` | a session that did one turn, then was refused at the 5-hour limit |
| `session-overage.jsonl` | a session served by paid extra usage |
| `session-no-windows.jsonl` | a session whose API responses carried no usage headers |

The refused, overage and no-windows sessions are the real CLI pointed
(`ANTHROPIC_BASE_URL`) at a local server answering with chosen
`anthropic-ratelimit-unified-*` headers, with an empty `CLAUDE_CONFIG_DIR` and a
fake `CLAUDE_CODE_OAUTH_TOKEN`. That is also the way to recapture them: no limit
has to be reached.
