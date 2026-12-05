# ADR-0005: Grimoire skills are delivered as a generated local plugin via `--plugin-dir`

- **Status:** Accepted (verified in M0 against Claude Code 2.1.326, see [M0-report](../roadmap/M0-report.md)); location amended by [ADR-0014](0014-skills-plugin-per-workflow.md): one plugin per environment **and workflow**
- **Date:** 2026-12-04

## Context
The `/grimoire:research` naming is Claude Code's plugin-namespaced form. Skills must be generated from workflows, must not modify the repo, and must not depend on a global install.

## Decision
For each environment, generate a plugin named `grimoire` at `~/.grimoire/runtime/claude/<env>/grimoire/` with one `skills/<name>/SKILL.md` per stage. Pass it on every launch with `--plugin-dir`. Hooks and context go in through `--settings` (hooks only) and `--append-system-prompt`.

## Consequences
- Nothing is written to `~/.claude` or `<repo>/.claude`.
- Changes to workflows only take effect at the next session launch or resume (Q-07).
- Depends on the `--plugin-dir`, `--settings`, `--add-dir`, `--session-id`, `--resume`, and `--append-system-prompt` flags. Minimum Claude Code version: **2.1.326**. Uses `--append-system-prompt-file` rather than `--append-system-prompt`.
