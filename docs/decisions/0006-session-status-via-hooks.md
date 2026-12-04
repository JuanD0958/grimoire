# ADR-0006: Session activity via Claude Code hooks → JSONL events

- **Status:** Accepted (verified in M0, see [M0-report](../roadmap/M0-report.md); real payloads in `spikes/hooks/samples/`)
- **Date:** 2026-12-04

## Context
The sidebar needs working, idle, and needs-attention indicators. Scraping the PTY screen is fragile. munder-difflin uses a hook shim attached via `--settings`.

## Decision
Per-session `settings.json` registers hooks that call the hidden `grimoire hook <event>` subcommand. It appends events to `~/.grimoire/runtime/sessions/<id>/events.jsonl`, which the TUI watches. The `UserPromptSubmit` hook also enforces approval gating.

## Alternatives
- A Unix socket server inside the TUI: lower latency but more moving parts. Can be revisited later.
- PTY output heuristics: rejected as primary, but "output in the last 2 s" may be used as a secondary hint.

## Consequences
- Filesystem-first, and it debugs easily (`tail -f events.jsonl`).
- Grimoire always writes the absolute path of its own binary (`os.Executable()`) into the hook command, so hooks don't depend on `PATH` and match the running version.
