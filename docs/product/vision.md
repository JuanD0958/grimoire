# Product Vision

## One-liner

**Grimoire is a terminal-native command center where you pick a ticket and land in a fully prepared, isolated Claude Code session, all inside one TUI.**

## The problem

Getting from "I've been assigned ESM-123" to "Claude Code is productively working on it" takes too many manual steps:

- Find the ticket and copy its context.
- Create a branch or worktree and `cd` into it.
- Make sure the right plugins, skills, and instructions are in place.
- Remember the research and plan from yesterday's session.
- Juggle several terminal tabs when working on more than one ticket.

## What Grimoire does

1. Runs as one TUI (`grimoire`), with tickets, sessions, and workflows in one place.
2. Pulls assigned tickets natively from Jira (later Linear).
3. Creates an isolated **git worktree and branch per ticket**.
4. Launches **real Claude Code processes in embedded PTYs** inside the TUI. Several sessions can run, keep going in the background, and be switched between without being killed.
5. Gives Claude Code Grimoire-generated **skills** (`/grimoire:research`, `/grimoire:plan`, and so on) that follow declarative workflows.
6. Persists the task's artifacts (ticket, research, plan, review) as Markdown and YAML, so the work can be resumed later.
7. Recommends and installs Claude Code plugins from existing marketplaces, always with approval.

Grimoire is **not** a coding agent. It manages the environment and orchestrates the workflow. **Claude Code does the engineering work.**

## Principles

| Principle | Meaning |
|---|---|
| Local-first | Everything lives on the developer's machine. No cloud in the MVP. |
| TUI-first | One interactive entry point, `grimoire`. It is not a pile of subcommands. |
| Real terminals | Claude Code runs in a genuine PTY. Grimoire never simulates or re-renders Claude's UI as fake output. |
| Runtime independence | Claude Code sits behind a runtime adapter. The core never imports Claude-specific code. |
| Filesystem-first | YAML and Markdown are the source of truth. No database ([ADR-0003](../decisions/0003-filesystem-only-persistence.md)). |
| Human approval | Plugin installs, settings changes, plan approval, and destructive operations need explicit consent. |
| Repository isolation | Each repo has its own environment, memory, and tasks. Each task gets its own worktree. |
| Don't touch what isn't ours | Grimoire never edits `CLAUDE.md`, the shared `.gitignore`, or `.claude/` settings in the repo. |
| Declarative workflows | YAML and Markdown only. No workflow programming language. |

## Target user

A professional developer on **macOS** ([ADR-0007](../decisions/0007-macos-first.md)) who:

- uses Claude Code daily,
- works from Jira (Linear later) tickets,
- often has 2–4 tickets in flight,
- works across several related repositories.

## MVP success criterion

> A developer runs `grimoire` in a registered repo and picks a real Jira ticket. Grimoire creates a worktree and opens an embedded Claude Code session. The developer runs `/grimoire:research` → `/grimoire:plan` → approves the plan in the TUI → `/grimoire:implement-plan` → `/grimoire:review`. They switch to a second ticket's session and back without losing anything, quit Grimoire, reopen it, and resume the first session with its artifacts and Claude conversation intact.

## Non-goals (MVP)

- Its own autonomous agent, or any multi-agent "office" metaphor.
- Its own plugin marketplace or plugin SDK.
- A database, vector store, or embeddings.
- Cloud sync, web dashboard, or desktop GUI.
- Runtimes other than Claude Code (the adapter interface exists; only one implementation ships).
- Windows support. It may come later, possibly as a separate app ([ADR-0007](../decisions/0007-macos-first.md)).
- Keeping sessions alive after Grimoire exits (no daemon). Sessions resume natively instead ([ADR-0010](../decisions/0010-session-lifetime-and-resume.md)).
