# Test fixtures

Small, fully synthetic recordings of the `claude` stream-json output, one scenario
per file. Nothing here comes from a real session: IDs, paths and file contents are
invented. Add a scenario by writing a new `.jsonl` file and a test that names it.
Only the fields the decoder reads (`internal/claude/wire.go`) need to be present.

| File | Behaviour it pins down |
|---|---|
| `read-and-search.jsonl` | Same-kind tool calls group into one activity; a message or a different kind breaks the run; denied call; structured output; ends on a pinned result with the context window learned. 7 calls (one hidden `StructuredOutput`), 3 tool activities. |
| `permission-denied.jsonl` | A denied tool returns an error and the denial is reported in the outcome. |
| `compaction.jsonl` | A compact boundary becomes a notice and is counted. |
| `failed-result.jsonl` | An error result is a failed, pinned result carrying its message. |
