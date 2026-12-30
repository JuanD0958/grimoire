# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Grimoire

Grimoire is a Go TUI (Bubble Tea) that hosts real Claude Code sessions in embedded PTYs, one git worktree per ticket, driven by declarative YAML/Markdown workflows. macOS first.

## Source of truth
- Start at `docs/README.md`. Product: `docs/product/`. Architecture: `docs/architecture/`. Decisions: `docs/decisions/`. Plan: `docs/roadmap/`.
- Unresolved items are in `docs/open-questions.md`. Don't turn them into silent assumptions. Ask, or propose an answer there.

## Where things live
- `cmd/grimoire`: composition root (the only place adapters are wired) and the `grimoire hook` bridge.
- `internal/{domain,ports,app,adapters,tui}`: layers (rules below). `assets/`: embedded built-in workflows and templates. `schemas/`: JSON Schemas for every YAML file. `spikes/`: separate M0 module.

## How the pieces fit (read across files)
- **One process, PTY children.** Each session is a `claude` child in a PTY (`adapters/pty`) whose cwd is the task's worktree; its output feeds a VT emulator (`adapters/vt`). The TUI redraws the visible terminal when the emulator is dirty, never once per output chunk. `app/sessions` owns spawn/switch/resume (resume = native `--resume`, ADR-0010).
- **Hook bridge.** Claude hooks run the hidden `grimoire hook <event>` subcommand (`cmd/grimoire`), which appends to `~/.grimoire/runtime/sessions/<id>/events.jsonl`. The session manager polls those files for activity state (ADR-0006).
- **Workflows → skills.** `domain/workflow` loads, merges (global `~/.grimoire/workflows/` + repo `<repo>/.grimoire/workflows/` overrides) and validates `workflow.yaml` + stage Markdown + `_protocols/`. `adapters/claude` generates one deterministic skills plugin per workflow (`~/.grimoire/runtime/claude/<env>/<workflow>/grimoire`), so stages appear as `/grimoire:<skill>` (ADR-0005, ADR-0014). Per-task stage state, approvals and artifacts live in `<repo>/.grimoire/tasks/<KEY>/` (`task.yaml`, `*.md`).
- **TUI ↔ app.** `internal/tui` is a flat package that declares its own narrow interfaces (`Sessions`, `Tasks`, `Tickets`, `Workflows`, … in `root.go`, `tickets.go`, `plan.go`). App services satisfy them, `cmd/grimoire` wires them via `tui.New(tui.Options{…})`, and TUI tests use fakes (`fake_sessions_test.go`). `docs/architecture/overview.md` shows `tui/components`/`screens` subpackages that don't exist.
- **Tests.** App-layer tests use `internal/app/apptest` (real temp git repos, fake trackers). TUI tests use `teatest` and golden files in `internal/tui/testdata/`.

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
- Single test: `go test ./internal/tui/ -run TestMainLayoutGolden` (any package, `-run <regex>`); add `-count=1` to skip the cache
- Arch rules only: `go test ./internal/archtest/`
- `make lint`: golangci-lint v2 (`.golangci.yml`; CI pins v2.15.0). `spikes/` is a separate Go module: excluded from `go test ./...` and lint, so build or test it from `cd spikes`
- CI also runs `go test -race -count=1 ./...` on Linux, so no test may depend on macOS or contain a data race. A separate Linux `lint` job runs golangci-lint and a `go mod tidy` drift check (`git diff --exit-code go.mod go.sum`): run `go mod tidy` after changing dependencies
- `make run`: build and start the TUI
- `make install` / `make link` / `make uninstall` (logic in `scripts/install.sh`, bash 3.2-compatible): copy or symlink to `$(BINDIR)` (default `~/.local/bin`). The running binary resolves symlinks and writes its real path into each session's hook settings, so with `make link` hooks call the repo's `bin/grimoire`. `make help` lists targets
- `make golden`: regenerate TUI golden files after an intended layout change
- `GRIMOIRE_HOME=/tmp/x ./bin/grimoire` runs against a throwaway home instead of `~/.grimoire`
- Headless E2E: `cd spikes && go build -o /tmp/pt ./ptypane`, then **from inside a scratch repo** run `GRIMOIRE_HOME=/tmp/h /tmp/pt -snapshot 10s -send '2s=\r;3s=y' -shots '5s' -- /path/to/bin/grimoire`. Grimoire registers its cwd on first run. Escapes: `\r`, `\e`, `\x1d` (no `\t`).
- Real-Claude checks: in the scratch home's `settings.yaml`, set `runtime.claude.extra_args: ["--model", "haiku", "--permission-mode", "acceptEdits"]`.

## Gotchas
- archtest rule 6 matches "Claude" anywhere outside `internal/adapters/claude` (comments, test strings, UI text). Get runtime-specific text from the adapter (e.g. `PluginManager.ScopeFile`).
- `assets/embed.go` uses `//go:embed all:workflows`; without `all:` the `_protocols/` folder is silently dropped.
- Built-in workflows are seeded once and never overwritten; changes reach existing homes only via `U` (Workflows tab). Bump `workflow_version`; `assets/workflows-previous.json` is frozen (pre-manifest homes only). A folder with a valid `.custom.json` marker (ADR-0016) is a custom workflow: status, `U` and seeding skip it, and the tab shows a notice if a built-in later takes its id. Only the install step (`app/workflows` `Install`/`Restore`, I/O in `fsstore`) writes that marker; it also keeps `.history/<id>/` (last 5 versions plus `index.yaml`) and a transient `.staging/` under `~/.grimoire/workflows/`, neither of which is a workflow.
- `workflow-creator` and `workflow-auditor` are **protected** (ADR-0016, ADR-0019): they live in `assets/protected/` (not `assets/workflows/`), are synced into `~/.grimoire/runtime/protected/` at every start by `Home.SyncProtected` (called in `runTUI` after the lock, never from `Init`) and loaded from there with source `protected`. Don't add a protected id to `assets/workflows/`, and keep their asset text free of the runtime vendor's name (`internal/archtest` checks it). Any new path that copies, overrides or updates workflows must refuse `workflow.IsProtected(id)`.
- teatest output streams only the changed cells: waiting on text from an earlier frame times out. Use `waitAll` or assert on `finalFrame`.
- If `CLAUDE_CONFIG_DIR` is a literal `~/...` path, `claude` creates a `./~` folder in its cwd; pass an absolute path when scripting it.
