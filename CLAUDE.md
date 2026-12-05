# Grimoire — instructions for AI coding assistants

Grimoire is a Go TUI (Bubble Tea) that hosts real Claude Code sessions in embedded PTYs, one git worktree per ticket, driven by declarative YAML/Markdown workflows. macOS first.

## Source of truth
- Start at `docs/README.md`. Product: `docs/product/`. Architecture: `docs/architecture/`. Decisions: `docs/decisions/`. Plan: `docs/roadmap/`.
- `idea.md` is the original brainstorm. If it conflicts with `docs/`, `docs/` wins.
- Unresolved items are in `docs/open-questions.md`. Don't turn them into silent assumptions. Ask, or propose an answer there.

## Working rules
- Work milestone by milestone (`docs/roadmap/`). Don't build ahead of the current milestone.
- Before changing a decision recorded in an ADR, propose a new ADR. Don't silently diverge.
- Layer rules (enforced by tests): `domain` is pure; `app` depends only on `domain` + `ports`; `tui` never imports `adapters`; only `adapters/claude` knows about Claude Code.
- No business logic in `internal/tui`. All I/O happens in `tea.Cmd`s.
- Persistence is YAML/Markdown on disk only. No databases.
- Never write to a repo's `CLAUDE.md`, `.gitignore`, or `.claude/`. Writes go through `fsstore.SafeJoin`.
- Secrets go only through `ports.Secrets`, which is backed by `~/.grimoire/secrets.yaml` (0600) or `env:` refs (ADR-0012). Never put secrets in any other file, log, argument, or prompt.

## Commands
- `make build`: builds `bin/grimoire` with version ldflags
- `make test`: `go test ./...`, including `internal/archtest` (layer rules + "only adapters/claude mentions Claude")
- `make lint`: golangci-lint v2 (`.golangci.yml`)
- `make run`: build and start the TUI
- `make golden`: regenerate TUI golden files after an intended layout change
- `GRIMOIRE_HOME=/tmp/x ./bin/grimoire` runs against a throwaway home instead of `~/.grimoire`
- `spikes/` is a separate Go module (M0 throwaway code); `go run ./ptypane -snapshot 3s -send '1s=\r' -- <cmd>` (from `spikes/`) renders any TUI headless, which is useful for end-to-end checks
