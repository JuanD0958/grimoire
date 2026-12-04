# ADR-0004: One git worktree per task; artifacts stay in the main repo

- **Status:** Accepted
- **Date:** 2026-12-04

## Decision
- Each task gets its own git worktree and branch at `~/.grimoire/worktrees/<env>/<KEY>/`. Claude Code runs there.
- Task artifacts live only in `<main-repo>/.grimoire/tasks/<KEY>/`. Claude reaches them through `--add-dir`.
- `.grimoire/` is excluded through `.git/info/exclude` (shared by all worktrees).

## Consequences
- Parallel tickets never collide in the working tree.
- Removing a worktree never loses artifacts.
- Untracked local files (`CLAUDE.local.md`, `.claude/settings.local.json`, `.env`) are missing in worktrees (Q-06).
- Worktree disk usage grows with the number of tasks. J5 offers cleanup.
