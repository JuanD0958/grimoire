# Roadmap

Ordered so that the **riskiest parts are proven first** and a usable vertical slice (ticket → embedded Claude session → workflow) exists by **M5**. Each milestone ends with something that can be demoed on macOS.

```text
M0 Spikes ─▶ M1 Foundation ─▶ M2 Embedded sessions ─▶ M3 Jira & tasks ─▶ M4 Workflows & skills ─▶ M5 E2E slice ★
                                                                                                    │
                                              M8 Memory, cross-repo, polish ◀─ M7 Plugin Intelligence ◀─ M6 Linear & GitHub
```

| M | Name | Detail | Demo |
|---|---|---|---|
| 0 | Spikes | [M0-spikes.md](M0-spikes.md) | Claude Code fully usable inside a throwaway Bubble Tea pane; CLI flags verified |
| 1 | Foundation | [M1-foundation.md](M1-foundation.md) | `grimoire` opens the themed shell, registers a repo, persists config |
| 2 | Embedded sessions | below | Start 2 Claude sessions in 2 worktrees, switch, quit, resume |
| 3 | Jira & tasks | below | Pick a real Jira ticket → task folder + worktree + session |
| 4 | Workflows & skills | below | `/grimoire:*` skills generated from YAML; stage state + approval in Plan tab |
| 5 | **E2E slice** ★ | below | The full [MVP success criterion](../product/vision.md#mvp-success-criterion) |
| 6 | Linear & GitHub | below | Linear tickets; PR status + review comments → feedback stage |
| 7 | Plugin Intelligence | below | Analyze repo → recommendations → inspect → approved install |
| 8 | Memory, cross-repo, polish | below | Memory editing, research sources, help, packaging (Homebrew) |

---

## M2 — Embedded sessions

**Goal:** turn the M0 spike into production-quality multi-session hosting.

- `app/sessions.SessionManager`: spawn, attach (set visible), switch, terminate, resume. Uses `ports.ProcessHost` and `ports.Terminal`.
- `adapters/pty`, `adapters/vt` (the emulator chosen in M0), `tui/components/terminal` renderer with throttled, dirty-only rendering.
- NAV/TERM modes, the prefix key, the session switcher (`w`), zoom (`prefix z`), and resize propagation.
- `adapters/git`: worktree add/remove, status, `EnsureInfoExclude`.
- A temporary "New scratch task" action (manual key + title) to exercise sessions before Jira exists.
- The `adapters/claude` launch spec (`--session-id`, `--resume`). Hooks: `grimoire hook` → events.jsonl → activity indicators.
- Session YAML persistence, quit flow, crash recovery (`suspended`).

**Acceptance:**
1. Two sessions run Claude Code at the same time in two worktrees. Switching between them never kills or garbles either one.
2. All of these work inside Grimoire with no visual corruption: a permission prompt, `Esc` interrupt, multi-line paste, `/` command menu, and resizing the window.
3. Background session activity shows up as `●`/`○`/`◆` within 1 s of the hook firing.
4. Quit with live sessions → confirm → no orphan processes (`ps` check). Reopen → sessions `suspended` → `Enter` resumes with conversation history.
5. Idle CPU usage with 3 idle sessions is < 3%.

## M3 — Jira & tasks

- `adapters/filesecrets` (`secrets:` and `env:` refs, 0600 enforcement), Settings → Integrations (add, test, rotate, remove Jira) with the guided token setup.
- `adapters/jira`: list assigned tickets, get issue, ADF→Markdown, cache.
- Tickets tab: list, filter, detail panel, refresh, stale/offline states.
- `app/tasks`: preflight checklist, create/resume task, `task.yaml` + `ticket.md`, branch naming from issue type, the J2 resume dialog.
- Manual tasks (`LOCAL-n`) replace the M2 scratch action.

**Acceptance:** with a real Jira Cloud site, assigned tickets for the configured project keys appear in under 3 s (cold). `Enter` produces `tasks/<KEY>/`, a worktree on a correctly named branch, and a live session. Re-selecting the ticket offers resume. The token exists only in `~/.grimoire/secrets.yaml` (mode 0600) and nowhere else on disk or in logs. Loosening the file to 0644 makes Grimoire refuse it with a clear fix. Inside a Grimoire session, asking Claude to read `secrets.yaml` is denied.

## M4 — Workflows & skills

- `domain/workflow`: schema validation, merge with provenance, DAG checks, the state machine (pure and table-tested).
- Built-in `software-development`, `bug-fix`, and `technical-investigation` (embedded, then seeded to `~/.grimoire/workflows` on init; moved here from M1).
- `adapters/claude`: generate the skills plugin, `--plugin-dir`, the appended system prompt, `--add-dir`.
- Artifact watcher → stage transitions; Plan tab with a stage list, artifact viewer (glamour), and approve/reject; approval gating in the `prompt` hook; `f` = run next stage.
- Workflows tab: list, effective view with provenance, scaffold an override.

**Acceptance:** `/grimoire:research` and `/grimoire:plan` show up in Claude's `/` menu inside a Grimoire session. Running them writes the artifacts into the main repo task folder, and the Plan tab updates live. `/grimoire:implement-plan` before approval is blocked with a clear message, and after approval it runs. A repo override that appends instructions shows up in the effective view and the regenerated SKILL.md. Global files are unchanged.

## M5 — End-to-end slice ★

- Workspace tabs **Context**, **Changes** (status + diff vs. base), and **Activity** (event timeline).
- Finish task (J5) with safe worktree/branch cleanup.
- Hardening: error states, empty states, narrow-terminal layout, `?` help overlay, logs.
- Dogfood: build part of Grimoire **with Grimoire** for at least 3 real tickets.

**Acceptance:** the [MVP success criterion](../product/vision.md#mvp-success-criterion) passes start to finish on a clean macOS account, following a written script (`docs/roadmap/e2e-script.md`, to be written during M5).

## M6 — Linear & GitHub

- Linear `Tracker`. One environment can use either Jira or Linear.
- GitHub (via `gh`): PR for the branch, checks status in the Changes tab, and review comments imported into `feedback.md` for `/grimoire:address-feedback`.

## M7 — Plugin Intelligence

See [plugin-intelligence.md](../architecture/plugin-intelligence.md). Resolve Q-06 (worktree vs. `local` scope) first.

**Acceptance:** on 3 different sample repos (Go, TS/React, Terraform), the analysis produces sensible, explained recommendations. Installing one shows the full inspection screen and needs approval, and it is visible in the next session.

## M8 — Memory, cross-repo research, polish

- Memory editor/viewer (opens `$EDITOR`), global knowledge, `research_sources` with read-only framing.
- Packaging: GoReleaser, Homebrew tap, `grimoire --version`.
- Scrollback/copy mode for the terminal pane (if not done in M2).
