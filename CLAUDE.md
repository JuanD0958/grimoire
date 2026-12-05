# Grimoire — instructions for AI coding assistants

Grimoire is a Go TUI (Bubble Tea) that hosts real Claude Code sessions in embedded PTYs, one git worktree per ticket, driven by declarative YAML/Markdown workflows. macOS first.

## Source of truth
- Start at `docs/README.md`. Product: `docs/product/`. Architecture: `docs/architecture/`. Decisions: `docs/decisions/`. Plan: `docs/roadmap/`.
- Unresolved items are in `docs/open-questions.md`. Don't turn them into silent assumptions. Ask, or propose an answer there.

## Where things live
- `cmd/grimoire`: composition root (the only place adapters are wired) and the `grimoire hook` bridge.
- `internal/{domain,ports,app,adapters,tui}`: layers (rules below). `assets/`: embedded built-in workflows and templates. `schemas/`: JSON Schemas for every YAML file. `spikes/`: separate M0 module.

## Working rules
- Work milestone by milestone (`docs/roadmap/`). Don't build ahead of the current milestone.
- Before changing a decision recorded in an ADR, propose a new ADR. Don't silently diverge.
- Layer rules (enforced by tests): `domain` is pure; `app` depends only on `domain` + `ports`; `tui` never imports `adapters`; only `adapters/claude` knows about Claude Code.
- No business logic in `internal/tui`. All I/O happens in `tea.Cmd`s.
- Persistence is YAML/Markdown on disk only. No databases.
- Grimoire (the product) never writes a user repo's `CLAUDE.md`, `.gitignore`, or `.claude/`; the only exception is a plugin install the user approved, done by the runtime CLI (M7). Writes go through `fsstore.SafeJoin`.
- Secrets go only through `ports.Secrets`, which is backed by `~/.grimoire/secrets.yaml` (0600) or `env:` refs (ADR-0012). Never put secrets in any other file, log, argument, or prompt.

## Commands
- `make build`: builds `bin/grimoire` with version ldflags
- `make test`: `go test ./...`, including `internal/archtest` (layer rules + "only adapters/claude mentions Claude")
- `make lint`: golangci-lint v2 (`.golangci.yml`)
- `make run`: build and start the TUI
- `make golden`: regenerate TUI golden files after an intended layout change
- `GRIMOIRE_HOME=/tmp/x ./bin/grimoire` runs against a throwaway home instead of `~/.grimoire`
- Headless E2E: `cd spikes && go build -o /tmp/pt ./ptypane`, then **from inside a scratch repo** run `GRIMOIRE_HOME=/tmp/h /tmp/pt -snapshot 10s -send '2s=\r;3s=y' -shots '5s' -- /path/to/bin/grimoire`. Grimoire registers its cwd on first run. Escapes: `\r`, `\e`, `\x1d` (no `\t`).
- Real-Claude checks: in the scratch home's `settings.yaml`, set `runtime.claude.extra_args: ["--model", "haiku", "--permission-mode", "acceptEdits"]`.

## Gotchas
- archtest rule 6 matches "Claude" anywhere outside `internal/adapters/claude` (comments, test strings, UI text). Get runtime-specific text from the adapter (e.g. `PluginManager.ScopeFile`).
- `assets/embed.go` uses `//go:embed all:workflows`; without `all:` the `_protocols/` folder is silently dropped.
- Built-in workflows are seeded once and never overwritten; changes reach existing homes only via `U` (Workflows tab). Bump `workflow_version`; `assets/workflows-previous.json` is frozen (pre-manifest homes only).
- teatest output streams only the changed cells: waiting on text from an earlier frame times out. Use `waitAll` or assert on `finalFrame`.
- If `CLAUDE_CONFIG_DIR` is a literal `~/...` path, `claude` creates a `./~` folder in its cwd; pass an absolute path when scripting it.
