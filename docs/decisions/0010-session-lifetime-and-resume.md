# ADR-0010: Session processes live as long as Grimoire; persistence via native resume

- **Status:** Accepted (verified in M2 with real Claude Code: quit → suspended → `--resume` restores the conversation)
- **Date:** 2026-12-04

## Context
"Persistent terminal sessions" could mean either of two things:
- (a) the processes survive Grimoire quitting, which needs a daemon like tmux-server, or
- (b) the conversations survive, through Claude Code's own `--resume`.

## Decision
MVP uses (b). Claude children are owned by the Grimoire process and terminated gracefully on quit (after confirmation). Grimoire passes its session UUID as `--session-id` and resumes with `claude --resume <uuid>` in the same worktree.

## Consequences
- No daemon, socket protocol, or reattach logic: a much smaller MVP.
- A long-running Claude task is interrupted if the user quits Grimoire. The quit dialog warns about it.
- A future `grimoired` background host could be added behind `SessionManager` without changing the TUI (Q-12).
