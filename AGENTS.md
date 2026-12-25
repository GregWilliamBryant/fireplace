# fireplace (fp) — agent guide

- Project intent and roadmap: [docs/project/design.md](docs/project/design.md)
- Engineering standards: [docs/standards/](docs/standards/)
- Agentic project standards (full text): [docs/standards/agentic-project-standards.md](docs/standards/agentic-project-standards.md)
- Claude permission protocol: [docs/standards/claude-permissions.md](docs/standards/claude-permissions.md)
- Unattended permission policy and its config: [docs/standards/unattended-policy.md](docs/standards/unattended-policy.md)
- Safety baseline checks and their sources: [docs/standards/safety-baseline.md](docs/standards/safety-baseline.md)
- Loop engine: iteration contract, endings and files: [docs/standards/loop-engine.md](docs/standards/loop-engine.md)
- Slash commands: [docs/standards/slash-commands.md](docs/standards/slash-commands.md)
- Pull request queue: settings, rules, state file: [docs/standards/pull-requests.md](docs/standards/pull-requests.md)
- Danger log: format of denied-call records and how to analyse them: [docs/standards/danger-log.md](docs/standards/danger-log.md)
- Agent guidance: [docs/agents/](docs/agents/)
- Autonomous delivery: [docs/agents/autonomous-loop.md](docs/agents/autonomous-loop.md)

## Commands
- Default (`make`): lint, build, test, then install every tool into `GOBIN`
- Lint: `make lint` (gofmt check, `go vet`, golangci-lint if present)
- Build: `make build` (writes `bin/fp`; tool `fireplace`, command `fp` via `cmd/fireplace/command`)
- Test: `make test`
- Install: `make install`
- Clean: `make clean`

## Tool conventions
Config follows the Go tool standards: shared `~/.config/tools/fireplace/config.json`, project-local `.local/tools/fireplace/config-local.json` (wins on conflict). Missing config means defaults.

Go 1.24 module `fireplace`; entry point `cmd/fireplace` (command `fp`), packages under `internal/`.
