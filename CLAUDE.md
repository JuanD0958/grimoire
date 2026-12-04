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
(to be filled in during M1: `make build`, `make test`, `make lint`, `make run`)
