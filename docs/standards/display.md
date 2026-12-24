# Display standard

The terminal display lives in `internal/presentation`.

## Palette

- All colours are named in `palette.go`; no other display file names a colour.
- Roles come from the Cozy theme's `vesper` flavour. `fp` reads
  `~/dev/theming/cozy-theme/palette.json` when present and falls back per role to
  a built-in copy.
- The terminal background is never painted.
- Without 24-bit colour, a 256-colour palette keeps categories distinct. With
  colour off, text cues carry the category.

| Category | Role | Text cue |
| --- | --- | --- |
| prompt | accent | `>` |
| thinking | muted | "Thinking" |
| message | text | "Response" |
| investigate | function | Read, Searched, Fetched |
| implement | keyword | Edited, Wrote |
| execute | accent-alt | Ran command |
| delegate | info | Delegated |
| result | success / error | `✓` / `✗` |
| danger | error, bold | `⚠`, "Stopped" |
| notice | warning | `!` |

Success always carries `✓`, and danger is bold with `⚠`, so neither depends on
hue alone.

## Rollups

- A rollup is one line: a verb from the classifier (`classify.go`), then the
  subject.
- The classifier reads the tool and its input only and never calls a model.
  Classes: edited, wrote, read, searched (Grep/Glob), ran command, fetched,
  delegated, thinking. An uncovered tool is named.
- Paths are relative to the working directory. When too long, leading
  components are replaced with `…` so the file name stays visible.
- A rollup of several calls gives the count and the distinct classes.
- The latest item stays expanded until the next action appears or the run ends.

## Layout

- A title line, then a status bar of zones separated by `│`: identity (session or
  spec), activity and progress, then model, usage and elapsed time.
- During a loop the bar carries the loop header's content.
- When narrow, the least important zones are dropped first; identity and activity
  are kept.
- Height is uncapped; the terminal scrolls.
- Non-terminal output is plain text without colour.

## Context and cache meter

- The status bar shows one meter while a session or spec loop runs: context size
  as a share of the model's context window, a bar split into cache-read,
  cache-write and uncached tokens, and the hit rate (cache-read share of context)
  for the latest model call. Before usage is reported it says it is waiting; on a
  narrow terminal it shows text percentages only.
- Cache-read, cache-write and uncached are distinguished by text or pattern as
  well as colour.
- The cache boundary and totals are exact, as reported by Claude.

## Detail mode

- In a spec loop on a terminal, `c` opens detail mode and `c` or `Esc` closes it;
  the loop keeps running. `fp -detail` browses the recorded iterations
  (`loop.jsonl`) after a loop has ended. Neither is offered off a terminal.
- Keys: `←`/`→` change page (cycling), `↑`/`↓` choose the iteration, `PgUp`/`PgDn`
  scroll.
- Pages: iteration table (marks a hit-rate drop), context map (vertical bar
  shaded by cache state, parts listed in order, split where a part straddles the
  boundary), iteration comparison (reused, added and changed tokens; first
  differing part when the cached prefix shrank).

## Estimate caveat

Claude reports only totals. Per-part sizes come from the session transcript
(found through the session id recorded per iteration) and are estimates, marked
as such. An unreadable transcript gives exact totals and "parts unavailable".
Transcript content is shown only on the terminal and never written elsewhere. No
model request is made.
