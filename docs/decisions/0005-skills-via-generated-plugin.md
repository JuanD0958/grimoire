# ADR-0005: Grimoire skills are delivered as a generated local plugin via `--plugin-dir`

- **Status:** Proposed (verify CLI behavior in M0)
- **Date:** 2026-12-04

## Context
The `/grimoire:research` naming is Claude Code's plugin-namespaced form. Skills must be generated from workflows, must not modify the repo, and must not depend on a global install.

## Decision
For each environment, generate a plugin named `grimoire` at `~/.grimoire/runtime/claude/<env>/grimoire/` with one `skills/<name>/SKILL.md` per stage. Pass it on every launch with `--plugin-dir`. Hooks and context go in through `--settings` (hooks only) and `--append-system-prompt`.

## Consequences
- Nothing is written to `~/.claude` or `<repo>/.claude`.
- Changes to workflows only take effect at the next session launch or resume (Q-07).
- Depends on the `--plugin-dir`, `--settings`, `--add-dir`, `--session-id`, `--resume`, and `--append-system-prompt` flags. The minimum Claude Code version is recorded after M0.
