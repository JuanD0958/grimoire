# TUI Specification

This spec merges the navigation from the original spec with the command-center layout from the UI appendix of `idea.md`. The **workspace** (sidebar + terminal) is the home screen and is scoped to the current environment. Global management screens are reached from the sidebar tabs.

## Layout

```text
┌─ ✦ GRIMOIRE · AI Development Command Center ──── esm-api ⎇ feat/esm-123 ── v0.1 ● ┐
├──────────────────────────────┬─────────────────────────────────────────────────────┤
│ Tickets  Sessions  Workflows │ ESM-123 · Add retry policy        Claude ● working  │
│ Plugins  Settings            │ [Terminal] Plan  Context  Changes  Activity         │
│──────────────────────────────│─────────────────────────────────────────────────────│
│ / filter                     │                                                     │
│ ▌ESM-123 Add retry policy    │        (live Claude Code PTY renders here)          │
│   In Progress · High · api   │                                                     │
│  ESM-130 Fix pagination bug  │                                                     │
│   To Do · Medium · api       │                                                     │
│──────────────────────────────│                                                     │
│ SESSIONS                     │                                                     │
│ ● ESM-123 claude feat/esm-123│                                                     │
│ ◆ ESM-130 claude fix/esm-130 │                                                     │
├──────────────────────────────┴─────────────────────────────────────────────────────┤
│ NAV  ↑↓ move  ⏎ start/open  tab focus  w sessions  f workflow  e env  ? help  q quit│
└────────────────────────────────────────────────────────────────────────────────────┘
```

- **Header** (1–2 rows): logo glyph `✦` (or `✧`/`⌖`, decided in M1), name, subtitle (hidden when narrow), environment, branch of the focused session (otherwise the main repo branch), version, and a health dot (runtime and integration status).
- **Sidebar** (~40%, minimum 32 cols): tabs, the active tab's list, and a **Sessions** mini-list that is always visible.
- **Workspace** (~60%): context header and tabs `Terminal | Plan | Context | Changes | Activity`.
- **Status bar** (1 row): current mode (`NAV` / `TERM`), context-sensitive shortcuts, and transient notices. In NAV mode the shortcuts come from the key table of the active context (see [Context-sensitive keys](#context-sensitive-keys)) and always end with `? help · q quit`.

### Sidebar tabs

| Tab | Content |
|---|---|
| Tickets | Assigned tickets and local tasks for the current environment in three groups, IN PROGRESS, OPEN and COMPLETED (COMPLETED starts collapsed), with filter and search. `←`/`h` collapse and `→`/`l` expand the selected group; `⏎` toggles on a group header. A collapsed header shows `◆` when a task inside needs you. COMPLETED holds local tasks that are done (tracker tickets that are closed are not listed) |
| Sessions | All sessions in the environment (live, suspended, exited), grouped by task |
| Workflows | Effective workflows (global and local), override scaffolding, effective-view preview |
| Plugins | Installed and enabled plugins, recommendations, marketplace browser |
| Settings | Environment settings, global settings, integrations (Jira and Linear: add, test, rotate, remove, import; GitHub Issues: add, test, remove through the `gh` login), the environment's ticket source (projects, teams, or the origin repository for GitHub), memory files, environments list. The workspace shows details for the selected row: status, last check, the full error with a remedy, and the keys that apply to that row type |

The **environment switcher** (`e`) is a modal list of registered environments plus "Register new…".

### Workspace tabs (for the selected session/task)

| Tab | Content |
|---|---|
| Terminal | The live PTY. The primary view. |
| Plan | Workflow stages with states, artifact status, approve/reject actions, and a rendered artifact viewer (`research.md`, `plan.md`, …) |
| Context | Task (branch, base, worktree, task folder, workflow, files), memory files offered to Claude, the last launch command one flag per line (argv, cwd, `GRIMOIRE_*` env from `launch.json`), then the rendered `ticket.md` |
| Changes | Push/merge state of the branch; the branch's pull request (GitHub via `gh`: state, review decision, CI checks with failing names, unresolved review threads, link; read-only); a file explorer of every file changed against the merge-base with the base branch (committed, uncommitted and untracked; `+a −d` counts, compact directory chains, a `✓` on files you marked viewed) over the selected file shown whole: syntax highlighted, line numbers, `+`/`−` gutter, added and removed lines tinted, opening on its first change. The explorer has focus on entry; the file view follows the selection. Binary files, symlinks and submodules show a one-line description. A file over 50 000 lines or 1 MB is not loaded when selected: the view says which limit it is over and offers `o` (load the whole file, up to 500 000 lines and 10 MB, without highlighting above 3000 lines) and `c` (load only its changes, with three lines of context and `⋯` for the lines left out; the separator says "changes only"). The choice is per file, kept across refreshes, and forgotten when the task changes. Read-only. Refreshes on `r` |
| Plan (addition) | Open evidence requests from `evidence.md` ("◆ Waiting for you (n)" with E-ids and titles); the ticket list shows "waiting for you: E2 …" and a notice appears when a new one opens |
| Activity | Timeline of hook events (prompts, tool uses, stops, notifications) merged with Grimoire actions from `activity.jsonl` (`✦`: task created, session started/resumed/ended, stage transitions, approvals, finish). Newest at the bottom; refreshes live |

Context, Changes and Activity show the attached session's task, or the selected Tickets-tab row's task. With the workspace focused, Context and Activity: `j/k` scroll, `pgdn/pgup`, `g/G` top/bottom, `r` refresh.

Changes (workspace focus, the explorer): `↑↓`/`j k` select a file or directory, `←→`/`h l`/`enter` collapse or expand a directory, `g/G` first/last row, `pgup/pgdn`/`space` scroll the file a page (`ctrl+u`/`ctrl+d` half a page), `}`/`{` next/previous change, `v` mark the file viewed, `u` next unviewed file, `o`/`c` load a large file whole or only its changes, `+`/`=` and `-` make the file list taller or shorter by 10% of the pane (it keeps at least 3 rows and leaves the file view at least 5; the share follows terminal resizes), `m` hides the file list behind the one-line `file n/N path` strip so the file view gets the pane (again, or `+`/`-`, to bring it back at its last size), `@` put a reference to the selected file or directory into the task's live session prompt (in the runtime's syntax, followed by a space, not submitted) and switch to the Terminal tab in TERM mode to type the question (with no live session, or for a path whose name the session can't take, such as one with `"`, `#` or control characters, it shows a notice and sends nothing; it never starts a session), `r` refresh, `d` finish the task. The prefix key (`ui.prefix_key`, default `Ctrl+]`) or `tab` returns to the sidebar; `esc` still clears a notice. Viewed marks, the file list's size and whether it is hidden live in memory only; the size and hidden state are kept when the task changes.

If no session is selected, the workspace shows the selected ticket's details and a **Start work** action.

## Input modes

The TUI hosts a live interactive program, so keys have to be routed without ambiguity. There are two modes ([ADR-0011](../decisions/0011-input-modes-and-prefix-key.md)).

| Mode | Where keys go | Enter | Leave |
|---|---|---|---|
| **NAV** | The Grimoire UI. Single-letter shortcuts are active. | default | `Enter`/`t` on a session → TERM |
| **TERM** | **Every key goes to the PTY** except the prefix key | `t`, `Enter` on a session | prefix, then `Esc` |

**Prefix key:** default `Ctrl+]`, configurable in `settings.yaml`. In TERM mode, prefix + key gives:

| Chord | Action |
|---|---|
| `prefix Esc` | Back to NAV mode (the session keeps running) |
| `prefix n` / `prefix p` | Next / previous session |
| `prefix 1..9` | Jump to session N |
| `prefix z` | Zoom: hide the sidebar, terminal goes full width |
| `prefix P` / `C` / `D` / `A` | Show Plan / Context / Changes (Diff) / Activity tab, in NAV mode (uppercase so they don't collide with `n`/`p`). In NAV mode `P C D A` and `[ ]` switch tabs directly (in a focused Plan tab, `A` adopts a changed workflow first) |
| `prefix prefix` | Send a literal prefix byte to the PTY |

> The default prefix must not clash with Claude Code's own keybindings. Validate it in the M0 spike ([Q-02](../open-questions.md)).

## NAV mode keybindings

| Key | Action |
|---|---|
| `↑/↓`, `j/k` | Move in lists |
| `Enter` | Start work on a ticket, or open a session (goes to TERM) |
| `Tab` / `Shift+Tab` | Cycle focus: sidebar ↔ workspace tabs |
| `1..5` | Switch sidebar tab |
| `t` | Toggle terminal focus (TERM mode) |
| `w` | Session switcher (modal, fuzzy) |
| `f` | Run workflow stage: picks the next stage and types `/grimoire:<skill>` into the session (Claude Code itself submits it) |
| `a` / `r` / `s` | Approve / reject (with a note) / skip (optional) the selected stage (Plan tab). For the workflow creator's `install` stage the tab first shows a review Grimoire reads from the draft folder (target id, new or the version it replaces, stages, lint findings, hash); `a` installs exactly that draft, and is refused if the draft changed since it was shown |
| `A` | Adopt a changed workflow for the task (Plan tab) |
| `P`, `[` / `]` | Plan tab; cycle workspace tabs |
| `n` | New manual task (`LOCAL-n`); the modal has a Workflow field (third `tab` stop, `←`/`→` or `h`/`l` to choose; the default is pre-selected; errored and protected workflows are not offered). On the Workflows tab (list focused): start the workflow creator for a new workflow (a `LOCAL-n` task titled "New workflow") |
| `o` | Scaffold a repo override of the selected workflow (Workflows tab); the list refreshes at once, the row stays selected and the pane shows the file path. Not offered on a workflow the repo already defines |
| `e` | Environment switcher. On the Workflows tab (list focused): edit the selected custom workflow with the creator (task "Edit workflow: <id>"); refused with a reason on built-ins, the protected creator and repository workflows |
| `/` | Filter the current list |
| `R` | Refresh tickets |
| `x` | Terminate the focused session (confirm) |
| wheel · `pgup/pgdn` · `shift+pgup/pgdn` | Scroll the Terminal tab. The wheel is forwarded to sessions that enabled mouse reporting (Claude Code scrolls its own full-screen UI; PgUp/PgDn, i.e. fn+↑/↓, work the same way). For programs drawing on the main screen, the wheel and `shift+pgup/pgdn` scroll Grimoire's scrollback ("↑ N lines up · esc returns"). The mouse is captured only while it's useful; then text selection needs ⌥/⇧-drag, which the status bar shows. `ui.mouse: false` turns capture off ([Q-03](../open-questions.md)) |
| `w` (start dialog) | Change the workflow suggested from the ticket type (only before a stage has started) |
| `b` (start dialog) | Edit the branch name of a new task (pre-filled with the default; `Enter` validates it, `Esc` goes back to the default). Not available for existing tasks or manual `LOCAL-n` tasks |
| `U` (Workflows tab) | Update the selected built-in workflow, or the shared protocols (their own selectable row), to this release; only on a row that has an update. The old copy goes to `workflows/.backup/` |
| `d` | Finish the selected/attached task (J5): mark done, optionally remove the clean worktree, then optionally delete the branch, each with its own confirmation |
| `?` | Help overlay with all bindings (scrolls with `j/k` when the terminal is short; shows the log file path) |
| `Esc` | Close modal or panel, go back |
| `/` then `Enter`, then `Esc` (Tickets tab) | `/` opens the filter and `Enter` applies it (the list shows `/ <text>  esc clears`). `Esc` in NAV mode clears an applied filter and returns to the full list. The filter searches every group, including collapsed ones: groups with matches show expanded with their match count, and groups without are hidden until the filter is cleared. A filter with no matches shows `No tickets match '<text>' · esc clears`; with no filter and no tickets it shows `No assigned tickets.` above the three empty groups. |
| `q` | Quit (confirm if sessions are live) |
| `q` / `Esc` while an action runs | While a blocking action runs (checking a ticket, resuming, testing an integration, …) `q` opens the quit confirm and `Esc` cancels the action if it is safe to cancel: checks, loads, resume and connection tests are; starting or creating a task, approvals, imports, removals and updates are not (`Esc` says so, `q` still quits). After 2 s the status bar shows elapsed time and the key, e.g. `Resuming ESM-123… 4s · esc cancel`. In a Settings form `Enter` is ignored while the action runs, `Esc` cancels it and `ctrl+c` opens the quit confirm (`q` types into the field) |

## Visual identity

Lip Gloss adaptive colors. Truecolor with ANSI-256 fallback.

| Token | Use | Truecolor |
|---|---|---|
| `bg` | Background (terminal default where possible) | `#0B0B10` |
| `fg` | Primary text | `#E6E6EF` |
| `muted` | Secondary text, borders | `#6B6B80` |
| `accent` | Selection, focus, logo | `#A78BFA` (violet) |
| `accent2` | Links, info, active tab | `#60A5FA` (electric blue) |
| `ok` | Running, healthy, done | `#34D399` |
| `warn` | High priority, needs attention | `#FBBF24` |
| `err` | Errors, blocked, crashed | `#F87171` |

Rules:
- Thin rounded borders in `muted`. The focused pane's border is `accent`.
- Selection uses a left bar `▌` in `accent` plus a subtle background tint.
- Activity glyphs: `●` working (ok, pulses gently), `○` idle, `◆` needs attention (warn), `✕` crashed (err), `◌` suspended (muted).
- No gradients beyond the logo, no big ASCII-art banners on the main screen, no animations except the activity pulse and spinners.

## Responsive behavior

| Width | Behavior |
|---|---|
| ≥ 120 cols | Full layout, 40/60 split |
| 90–119 | Sidebar fixed at 34 cols, header subtitle hidden |
| 60–89 | Sidebar collapses to a drawer (`Tab` toggles). The workspace is full width. |
| < 60 or < 20 rows | A "Terminal too small" notice. Live sessions keep running. |

- The PTY is resized (`TIOCSWINSZ`) whenever the terminal pane's inner size changes, including zoom and drawer toggles.
- There is never horizontal overflow: text truncates with `…`.

## Context-sensitive keys

The key tables live in `internal/tui/keys/contexts.go`, one per context. The status bar shows three to five bindings of the active context; `?` opens the help overlay with the context's full table first, then the global keys (a global key that the context overrides is marked "overridden here"), then TERM and scrolling. A test (`keys_drift_test.go`) fails when a handler handles a key that no table lists, or a table lists a key its handler doesn't handle.

| Context | Where | Bar |
|---|---|---|
| Tickets | Tickets sidebar tab | `↑↓ move · ⏎ open · / filter · n new task · R refresh` |
| Sessions | Sessions sidebar tab | `↑↓ move · ⏎ open · t terminal · x end · w sessions` |
| Plan | Plan tab, workspace focus | `↑↓ stage · a approve · r reject · f next stage` |
| Context / Activity | those tabs, workspace focus | `↑↓ scroll · g/G ends · r refresh · tab focus` |
| Changes | Changes tab, workspace focus | `↑↓ file · }{ change · v viewed · @ ask · tab focus` |
| Workflows | Workflows sidebar tab | `↑↓ move · ⏎ preview · tab focus` |
| Workflows preview | Workflows tab, workspace focus | `↑↓ stage · pgup/pgdn scroll · tab focus` |
| Plugins | Plugins sidebar tab | `↑↓ move · a analyze · i install` |
| Settings | Settings sidebar tab | `↑↓ move · t test · r rotate · d remove` |

Keys that the view already hides when they would not work (`s` skip on a stage that isn't optional, `n`/`e`/`o`/`U` on Workflows) stay off the bar; the view's own hint line shows them when they work, and the help always lists them. Hints depend on the tab and focus only, so the help marks a global key "(overridden here)" when the context normally takes it, even in the rare case where the context's handler lets it through (for example `n` on Workflows without the workflow creator).
