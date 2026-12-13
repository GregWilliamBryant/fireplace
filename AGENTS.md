# fireplace (fp) — agent guide

- Project intent and roadmap: [docs/project/design.md](docs/project/design.md)
- Engineering standards: [docs/standards/](docs/standards/)
- Agentic project standards (full text): [docs/standards/agentic-project-standards.md](docs/standards/agentic-project-standards.md)
- Agent guidance: [docs/agents/](docs/agents/)
- Autonomous delivery: [docs/agents/autonomous-loop.md](docs/agents/autonomous-loop.md)

## Commands
- Build: `make build` (writes `bin/fp`)
- Test: `make test`
- Vet: `make vet`
- Install: `make install` (into `GOBIN`)

Go 1.24 module `fireplace`; entry point `cmd/fp`, packages under `internal/`.
