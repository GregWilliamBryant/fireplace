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
