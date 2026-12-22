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
| 9 | Living specs | below | A finished task's requirements are merged into `.grimoire/specs/`; the next task reads them |

---

## M2 — Embedded sessions

> **Status: Implemented on `milestone/m2-embedded-sessions`, 2026-12-04.** All 5 acceptance criteria verified with real Claude Code 2.1.326 (headless E2E in a real PTY, see below).

**Goal:** turn the M0 spike into production-quality multi-session hosting.

- `app/sessions.SessionManager`: spawn, attach (set visible), switch, terminate, resume. Uses `ports.ProcessHost` and `ports.Terminal`.
- `adapters/pty`, `adapters/vt` (the emulator chosen in M0), `tui/components/terminal` renderer with throttled, dirty-only rendering.
- NAV/TERM modes, the prefix key, the session switcher (`w`), zoom (`prefix z`), and resize propagation.
- `adapters/git`: worktree add/remove, status, `EnsureInfoExclude`.
- A temporary "New scratch task" action (manual key + title) to exercise sessions before Jira exists.
- The `adapters/claude` launch spec (`--session-id`, `--resume`). Hooks: `grimoire hook` → events.jsonl → activity indicators.
- Session YAML persistence, quit flow, crash recovery (`suspended`).

**Acceptance:**
1. [x] Two sessions run Claude Code at the same time in two worktrees. Switching between them never kills or garbles either one. *(E2E: LOCAL-1/LOCAL-2 answered PONG/PING; `prefix p` restored LOCAL-1's screen; `TestTwoSessionsSwitchTerminateResume`)*
2. [x] All of these work inside Grimoire with no visual corruption: a permission prompt, `Esc` interrupt, multi-line paste, `/` command menu, and resizing the window. *(Same emulator + patches as the M0 human-verified spike; trust dialog answered with forwarded arrows in E2E; paste/resize routing in `TestTermModeRouting`. A hands-on pass is still recommended.)*
3. [x] Background session activity shows up as `●`/`○`/`◆` within 1 s of the hook firing. *(Hook bridge → events.jsonl, polled at 4 Hz: ≤ 250 ms; E2E recorded session-start/prompt/stop/session-end)*
4. [x] Quit with live sessions → confirm → no orphan processes (`ps` check). Reopen → sessions `suspended` → `Enter` resumes with conversation history. *(E2E: `pgrep` empty, both YAMLs `suspended`, resumed LOCAL-2 remembered "PING")*
5. [x] Idle CPU usage with 3 idle sessions is < 3%. *(E2E: `top` sampled Grimoire at 0.0% ×4 with 3 idle sessions; rendering is event-driven, no idle ticker)*

**Notes from M2:**
- The adapter scrubs the *parent* Claude Code session's env vars (`CLAUDECODE`, `CLAUDE_CODE_CHILD_SESSION`, `CLAUDE_CODE_MESSAGING_TOKEN`, …) when Grimoire is started from inside Claude Code. Otherwise the child turns transcript saving off (breaking resume) and inherits a token.
- Emulator responses (key encodings, query replies) go through an unbounded queue to the PTY, so a big paste can never deadlock the emulator lock against a blocked child.
- An empty repository (no commits) can't have worktrees; Grimoire reports git's error.
- Scratch tasks (`n`) are the M2 stand-in; M3's manual `LOCAL-n` tasks replace them.

## M3 — Jira & tasks

> **Status: Implemented on `milestone/m3-jira-tasks`, 2026-12-04.** Acceptance verified against a real Jira Cloud site (see below).

- `adapters/filesecrets` (`secrets:` and `env:` refs, 0600 enforcement), Settings → Integrations (add, test, rotate, remove Jira) with the guided token setup.
- `adapters/jira`: list assigned tickets, get issue, ADF→Markdown, cache.
- Tickets tab: list, filter, detail panel, refresh, stale/offline states.
- `app/tasks`: preflight checklist, create/resume task, `task.yaml` + `ticket.md`, branch naming from issue type, the J2 resume dialog.
- Manual tasks (`LOCAL-n`) replace the M2 scratch action.

**Acceptance:** with a real Jira Cloud site, assigned tickets for the configured project keys appear in under 3 s (cold). `Enter` produces `tasks/<KEY>/`, a worktree on a correctly named branch, and a live session. Re-selecting the ticket offers resume. The token exists only in `~/.grimoire/secrets.yaml` (mode 0600) and nowhere else on disk or in logs. Loosening the file to 0644 makes Grimoire refuse it with a clear fix. Inside a Grimoire session, asking Claude to read `secrets.yaml` is denied.

Results (2026-12-04, real Jira Cloud, Claude Code 2.1.326):
- [x] 36 assigned ESM tickets in 482 ms cold.
- [x] `Enter` → preflight checklist → `tasks/ESM-84083/{task.yaml,ticket.md}`, worktree on `task/esm-84083-…` (type Task → `task/`; Bug → `fix/`, Story/Improvement → `feat/`), live session. Claude read `ticket.md` from the task folder.
- [x] Re-selecting the ticket offers **⏎ resume last session · n new session**.
- [x] Token scan of the test home, repo, worktree, logs and Claude transcripts: no copies (only `~/.grimoire/secrets.yaml`).
- [x] 0644 → "secrets file is readable by other users (mode 0644)… Fix: chmod 600 …" in the Tickets tab and status bar.
- [x] Asking Claude (in a session) to read `secrets.yaml` → denied by the `--settings` deny rule ("File is in a directory that is denied by your permission settings").

Notes from M3:
- **Import from old config:** Settings → Integrations offers to import `jira_base_url/jira_email/jira_api_token` from a legacy `~/.grimoire/config.yaml` (tested first; the old file is untouched).
- If `secrets.yaml` is a symlink, its target is added to the deny rules too.
- `git worktree prune` runs before creating a worktree, so a worktree folder deleted by hand can be recreated.

## M4 — Workflows & skills

> **Status: Implemented on `milestone/m4-workflows-skills`, 2026-12-04.** Acceptance verified with real Claude Code 2.1.326 (see below).

- `domain/workflow`: schema validation, merge with provenance, DAG checks, the state machine (pure and table-tested).
- Built-in `software-development`, `bug-fix`, and `technical-investigation` (embedded, then seeded to `~/.grimoire/workflows` on init; moved here from M1).
- `adapters/claude`: generate the skills plugin, `--plugin-dir`, the appended system prompt, `--add-dir`.
- Artifact watcher → stage transitions; Plan tab with a stage list, artifact viewer (glamour), and approve/reject; approval gating in the `prompt` hook; `f` = run next stage.
- Workflows tab: list, effective view with provenance, scaffold an override.

**Acceptance:** `/grimoire:research` and `/grimoire:plan` show up in Claude's `/` menu inside a Grimoire session. Running them writes the artifacts into the main repo task folder, and the Plan tab updates live. `/grimoire:implement-plan` before approval is blocked with a clear message, and after approval it runs. A repo override that appends instructions shows up in the effective view and the regenerated SKILL.md. Global files are unchanged.

Results (2026-12-04, real Claude Code, Haiku):
- [x] Claude's `/` menu lists `/grimoire:plan`, `/grimoire:review`, … ("(grimoire) Grimoire stage …").
- [x] `f` ran `/grimoire:validate`; `/grimoire:research` and `/grimoire:plan` wrote `validation.md`, `questions.md`, `research.md`, `plan.md` into the main repo's task folder; the Plan tab moved them to done / awaiting approval within ~1 s and rendered `plan.md`.
- [x] `/grimoire:implement-plan` before approval → "UserPromptSubmit operation blocked by hook: Planning not approved yet. Approve it in Grimoire → Plan tab (a), then run this again." After `a` (approval recorded with user + artifact SHA-256), `f` ran it and `hello.go` was created.
- [x] An override scaffolded with `o` and an appended `instructions` file shows as "Implementation … [global] local: instructions" in the effective view, and in the regenerated `skills/implement-plan/SKILL.md`. Global workflow files: checksums unchanged. The task shows "Workflow changed since this task started · A adopt" (Q-07).

Notes from M4:
- **Gates block only `requires: approved` dependencies.** Ordering dependencies (`done`) are guidance: `f` follows them, but you can run any ungated skill by hand.
- `f` refuses to re-run a stage awaiting approval and says to approve (a) or reject (r) it.
- Artifact changes are detected by **polling** the task's output files (≈1 Hz, SHA-256 compare) rather than fsnotify; it reuses the hook-poll loop and has no idle cost when no session is live.
- The hook bridge reads a per-session `gates.json` (written at launch) plus `task.yaml`; if it can't read the state for a gated skill it fails closed.

## M5 — End-to-end slice ★

- Workspace tabs **Context**, **Changes** (status + diff vs. base), and **Activity** (event timeline).
- Finish task (J5) with safe worktree/branch cleanup.
- Hardening: error states, empty states, narrow-terminal layout, `?` help overlay, logs.
- Dogfood: build part of Grimoire **with Grimoire** for at least 3 real tickets.

**Acceptance:** the [MVP success criterion](../product/vision.md#mvp-success-criterion) passes start to finish on a clean macOS account, following a written script ([e2e-script.md](e2e-script.md)).

> **Status: Implemented on `milestone/m5-e2e-slice`, 2026-12-04.** The tabs, the finish flow and hardening are done. The MVP flow passes headless with real Claude Code 2.1.326 (Haiku) on manual tasks. **Still open:** a run of [e2e-script.md](e2e-script.md) with real Jira on a clean account, and the 3-ticket dogfood. Both need the user.

Results (2026-12-04, real Claude Code, Haiku, scratch repo, manual tasks):
- [x] Context tab: task paths, 3 memory files, launch argv/cwd/`GRIMOIRE_*` env, rendered `ticket.md`.
- [x] Changes tab: the branch state ("never pushed · 1 commit(s) not on main"), untracked files, and a colored diff against the merge-base. *(Changed 2026-12-21, LOCAL-12: the tab is now a file explorer over a whole-file view of the selected file, highlighted, opening on its first change; see [tui-spec](../product/tui-spec.md).)*
- [x] Activity tab: Grimoire actions (✦) merged with hook events, refreshed live.
- [x] MVP flow: `/grimoire:research` → `/grimoire:plan` → `a` in the Plan tab → `/grimoire:implement-plan` → `/grimoire:review` wrote `research.md`, `plan.md`, `implementation.md` and `review.md`. The Plan tab showed done/approved/done/done.
- [x] Switched to a second task (LOCAL-3 answered PONG) and back (`prefix p`): LOCAL-2's screen was intact.
- [x] Quit: no `claude` processes left and every session `suspended`. Reopened and resumed LOCAL-2 from the Sessions tab: it listed the four skills it had run and what `Farewell()` returns.
- [x] Finish (J5) on real git: a dirty worktree blocks removal. When clean, `w` → `y` removed the worktree. The branch-delete step warned "1 commit(s) are not on main and not pushed; they will be lost", and `y` deleted it. The task became `done` and its artifacts were kept.
- [x] Narrow layout (60×20): tabs, help and the finish dialog all fit (`TestNarrowTabsHelpFinish`).

Notes from M5:
- **Emulator fix:** cvt ended OSC strings at the first non-ASCII byte. Claude Code's titles (`✳ …`) therefore leaked onto the screen, e.g. as "commit thise creation" in the input box. `adapters/vt` now filters OSC sequences before cvt: titles (OSC 0/1/2) are handled directly, and other OSCs with non-ASCII bytes are dropped. Worth reporting upstream.
- The session's launch (`argv`, cwd, `GRIMOIRE_*` env only) is saved as `runtime/sessions/<id>/launch.json` for the Context tab. Grimoire actions go to `tasks/<KEY>/activity.jsonl`.
- Memory files (`.grimoire/memory/*.md`) are now listed in the appended system prompt, as claude-adapter.md specifies.
- The Changes diff is against the merge-base with the base, or with `<x>` when the base `origin/<x>` doesn't exist (a repo without a remote). Untracked files are listed but aren't in the diff. *(Changed 2026-12-21, LOCAL-12: untracked files now appear in the tree and show every line as added.)*
- **Scrolling (user report):** Claude Code draws a full-screen UI on the alternate screen, so the emulator has no scrollback; Claude scrolls itself on PgUp/PgDn and wheel events. Grimoire passed keys through but not the mouse, and terminals turned the trackpad into ↑/↓, which stepped through Claude's prompt history. The wheel is now forwarded when the session enabled mouse reporting; for main-screen programs Grimoire shows its own scrollback (Q-03 revised). Verified with real Claude: wheel over the pane scrolled a 150-line answer back to line 114.
- Deleting a branch uses `git branch -D` only after the user confirms losing unmerged and unpushed commits. Removing a worktree never forces.

## M6 — Linear & GitHub

> **Status: Implemented on `milestone/m6-linear-github`, 2026-12-04.**

- Linear `Tracker`. One environment can use either Jira or Linear.
- GitHub (via `gh`): PR for the branch and checks status in the Changes tab. *(Changed 2026-12-04: review comments are no longer imported by Grimoire; `/grimoire:address-feedback` has the agent fetch unresolved threads itself, see [integrations.md](../architecture/integrations.md#github-m6).)*

Decisions (user, 2026-12-04): import the Linear key from the old config like Jira; `gh` only (no token fallback yet); review threads handled by the agent in the skill; GitHub verified with fakes only (no real PR used).

Results (2026-12-04):
- [x] Linear against the real API: imported `linear_api_token` from the old config through Settings (tested first; old file untouched). The team picker listed 18 teams. The Tickets tab showed assigned issues ordered Urgent → High → Medium with status and team, and the detail pane rendered the Markdown description. The scratch copy of the key was deleted afterwards.
- [x] Settings: add/rotate/remove/import Linear, status per integration, source picker when Jira and Linear both exist (`TestImportLinearThenBindTeams`, `TestSourcePickerWithTwoIntegrations`).
- [x] PR panel with a fake `gh`: state, review decision, checks (pass/fail/pending/skipped with failing names), unresolved-thread count and the address-feedback hint; "no PR yet", "run `gh auth login`" and "no GitHub remote" states (`internal/adapters/github`, `TestPullRequestPanel*`).
- [ ] Real GitHub check: not run (fakes only, by choice).

Notes from M6:
- Built-in workflows are seeded once per workflow folder and never overwritten, so existing homes keep the old `address-feedback` text until the user updates `~/.grimoire/workflows/software-development/stages/feedback/instructions.md` (or deletes that workflow folder to reseed it).

### M6 follow-up: GitHub Issues tracker

> **Status: Implemented on `task/6-github-issues-tracker`, 2026-12-15** (issue #6). Completes the GitHub tracker that [ADR-0008](../decisions/0008-jira-first.md) planned for M6, following the recorded "`gh` only" decision ([integrations.md](../architecture/integrations.md#github-issues-m6-follow-up)), so there's no new ADR.

Decisions (user, 2026-12-15): `gh` only (no token); keys are `REPO-n`; the environment's origin repository only.

- Settings → Integrations: **Add GitHub** (id only), status from the `gh` login, remove; GitHub in the source picker.
- Tickets bound to the origin `owner/repo`; open issues assigned to `@me`, newest update first; detail with comments, the issue type and parent, sub-issue and blocking links.
- `Tracker.Get` now receives the bound projects; `Git.RemoteURL` added.

Results (2026-12-15):
- [x] Adapter read-only against the real repository: `gh` login found, `GRIMOIRE-6` listed and fetched, `GRIMOIRE-999` → not found.
- [x] Settings flows with fakes (`TestAddGitHubThenBindOrigin`, `TestAddGitHubWithoutGH`, `TestGitHubNoOrigin`, `TestGitHubStatusAndRemove`, `TestTicketsTabGitHubErrors`).
- [x] Real binary in a scratch home and repo (origin `git@github.com:JuanD0958/grimoire.git`): **Add GitHub** showed `✓ esmata86`, the picker offered the origin repository already selected, the Tickets tab listed `GRIMOIRE-6` with its body, and starting it wrote `ticket.md` with `Source: github`, the issue URL and the untrusted-data notice. Nothing was written to GitHub.
- [ ] Parent and sub-issue link JSON checked against fixtures only (no public issue with visible links was found).
- Note: the task worktree was created under the real `~/.grimoire/worktrees`, not the scratch `GRIMOIRE_HOME` (existing behavior, unrelated to this change; cleaned up by hand).

## M7 — Plugin Intelligence

See [plugin-intelligence.md](../architecture/plugin-intelligence.md). Resolve Q-06 (worktree vs. `local` scope) first.

**Acceptance:** on 3 different sample repos (Go, TS/React, Terraform), the analysis produces sensible, explained recommendations. Installing one shows the full inspection screen and needs approval, and it is visible in the next session.

> **Status: Implemented on `milestone/m7-plugin-intelligence`, 2026-12-04.** Decisions (user): official catalog only; acceptance on the user's real repos; one real install in a scratch repo, uninstalled afterwards.

Results (2026-12-04, Claude Code 2.1.326):
- [x] Real install: scratch Go repo → Plugins tab recommended `gopls-lsp` ("Repo uses Go (go.mod, 1 .go file(s)); the plugin is built for it"), inspection showed the `gopls` LSP + risk summary; scope screen → command + file screen → `y` installed it at local scope (`.claude/settings.local.json` updated by the CLI). In a new Grimoire session (task worktree), `/plugin` → Installed listed `gopls-lsp` under *Local* ✔. Uninstalled afterwards (registry empty; Claude keeps its download cache).
- [x] Matcher tuned on the real official catalog (Go → gopls-lsp, github; TS/React → typescript-lsp, playwright; Terraform → terraform; Jira source → atlassian; GitLab CI → gitlab).
- [x] User test (2026-12-04): the `atlassian` plugin, recommended and installed through Grimoire, worked fine.
- [ ] Analysis on the user's 3 real repos (Go, TS/React, Terraform): not run yet.

## Workflows v2 (between M7 and M8)

> **Status: Implemented on `workflows-v2`, 2026-12-04.** [ADR-0013](../decisions/0013-spec-driven-hitl-workflows.md), [ADR-0014](../decisions/0014-skills-plugin-per-workflow.md).

Spec-driven, human-in-the-loop workflows: ticket context first (ticket.md now has comments, linked issues and pages), shared protocols (checkpoints, evidence requests), dual-track discovery (bug → root cause analysis, feature → spec), workflow picked by ticket type, evidence requests tracked in the UI, built-in update prompt, skills plugin per workflow.

Verified with real Claude Code (Haiku), scratch repo with a planted discount bug, task routed to `bug-fix` via `workflows_by_type`:
- [x] `/grimoire:context` stopped at "⏸ Checkpoint: context" with grounded findings (`total.go:14–17`), assumptions and numbered questions, and waited.
- [x] Root cause: reproduction test failing with -20/-200/-1000, mechanism identified, questions on intent and data repair.
- [x] After answers, the agent opened `## E1 · open · Negative stored totals grouped by discount_pct` (exact read-only SQL, where, why, expected shape) and stopped. Grimoire showed the "needs you: E1" notice, "waiting for you: E1" on the ticket row, and "◆ Waiting for you (1)" in the Plan tab.
- [x] Built-in update: startup notice "2 built-in workflow update(s)", `U` replaced `bug-fix` and `_protocols` with backups in `workflows/.backup/`; `A` adopted on the task.
- Fixes from the run: the checkpoint protocol now forbids starting the next stage on its own (Haiku moved from context into root cause after an answer); the RCA "hypotheses" checkpoint is mandatory; the Plan tab warns when approving with open evidence requests.
- [ ] Ticket enrichment against real Jira/Linear APIs (comments, links, remote links): tested with fakes only.

## Editable branch name (between M7 and M8)

> **Status: Implemented on `task/editable-branch-name`, 2026-12-07.** Backlog-style addition, no ADR needed.

- In the start dialog for a new task, `b` edits the branch name (pre-filled with the default from `branch_prefix`, key and title). `Enter` validates it (format and existence); `Esc` returns to the default.
- Existing tasks keep their stored branch. Manual `LOCAL-n` tasks keep the default name (out of scope).
- Out of scope, tracked in [Q-19](../open-questions.md): a `branch_prompt` setting, renaming existing tasks' branches.
- Follow-up (2026-12-22): a Linear ticket's suggested branch name (`branchName`) is the default for a new task when it is a valid name; `branch_prefix` is then not used. Jira, GitHub and manual tasks are unchanged.

## M8 — Memory, cross-repo research, polish

- Memory editor/viewer (opens `$EDITOR`), global knowledge, `research_sources` with read-only framing.
- Packaging: GoReleaser, Homebrew tap, `grimoire --version`.
- Scrollback/copy mode for the terminal pane (if not done in M2).

## M9 — Living specs

> **Status: Implemented on `task/local-5-living-specs`, 2026-12-07** (verified, including real-model runs of the context, spec and archive stages). [ADR-0015](../decisions/0015-living-specs.md); backlog #1.

**Goal:** a task's approved requirements stop evaporating. They are merged into per-capability specs that later tasks read.

- `archive` stage (optional, after `review`), delta-aware `context` and `spec` stages, `specs/index.md`, provenance and change log, concurrent-change warning.
- `specs.external_dir` in `project.yaml` as an opt-in second target.
- Sessions of workflows with an `archive` stage get the private `specs/` folder as an extra directory and in the task context; other workflows get nothing.
- Non-blocking nudge in the Plan tab and the finish dialog when archive is pending or skipped.
- `software-development` workflow_version 2.1.0 (press `U`, then `A` on tasks).

**Acceptance** (full list in the task's `spec.md`, scenarios R1.S1–R14.S4):
1. [x] The built-in has an optional `archive` stage with the hook gate on spec approval; other built-ins are unchanged. *(`TestArchiveStageInBuiltin`)*
2. [x] Sessions of workflows with an `archive` stage launch with the specs folder as an extra directory, on new and resumed sessions, and the folder is created if missing; other workflows get none. *(`TestLaunchOffersLivingSpecs`, `TestLaunchWithoutArchiveStageOffersNoSpecs`, `TestLaunchAddsSpecsDirAndPromptLines`, `TestSpecsAccess*`)*
3. [x] The reminder appears and never blocks finishing. *(`internal/tui/archive_nudge_test.go`)*
4. [x] A task on 2.0.0 keeps its stage states after `U` and `A`; `archive` starts pending. *(`TestAdoptingArchiveStageKeepsStates`)*
5. [x] With a real model (Sonnet, headless), `/grimoire:archive` proposes before writing, stops on an unknown name, warns on concurrent changes, stops when a file changes during the checkpoint, reports partial writes, and is idempotent. Not yet run through the TUI: [e2e-script.md § 9](e2e-script.md).
