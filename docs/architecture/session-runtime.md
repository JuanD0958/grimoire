# Session Runtime: Embedded PTYs

This is the **highest-risk subsystem**. Milestone M0 exists to prove it works before anything else is built ([roadmap](../roadmap/M0-spikes.md)).

## Goal

Run real Claude Code processes inside the Grimoire TUI with full fidelity: colors, cursor, alt-screen, Ink redraws, permission prompts, keyboard shortcuts, paste, and resize. Several of them run at once, keep running in the background, and can be switched between instantly.

## Pipeline

```text
          keys (TERM mode)                        render tick (dirty only)
TUI ─────────────────────────▶ encoder ──▶ PTY master ──▶ claude (child)
 ▲                                            │
 │ View(): Snapshot() → styled cells          │ output bytes
 │                                            ▼
 └──────────── Terminal (VT emulator) ◀── reader goroutine (per session)
```

Per session:

1. **Spawn.** `creack/pty.StartWithSize(cmd, size)`, where `cmd` is built from the `Runtime.LaunchSpec` (argv, env, cwd = worktree). Env adds `TERM=xterm-256color` and `COLORTERM=truecolor`, plus `GRIMOIRE_SESSION_ID`, `GRIMOIRE_TASK_DIR`, and `GRIMOIRE_ENV_ID`.
1b. **Responses.** The emulator's replies (encoded keys, pastes, query answers) are copied into an unbounded queue that a separate goroutine writes to the PTY, so the emulator never blocks on a child that isn't reading.
2. **Read loop.** A goroutine reads the PTY into a 32 KiB buffer, calls `terminal.Write(buf)` (protected by a mutex), sets `dirty=true`, and updates `last_output_at`.
3. **Render.** Output signals the TUI (coalesced), which schedules one frame at `ui.fps`; with no output there are no wakeups. If the **visible** session is dirty, it takes a `Snapshot()` and renders the cells to a string. Each row's runs of equal style are merged into a single Lip Gloss/ANSI sequence. Background sessions keep feeding their emulators but are not rendered.
4. **Input.** In TERM mode each `tea.KeyMsg` is encoded back into bytes (arrows → `ESC [ A`, alt → `ESC` prefix, ctrl combinations, function keys, bracketed paste), written to the PTY master, and never handled by Grimoire, except for the prefix key.
5. **Resize.** When the terminal pane's inner size changes, Grimoire calls `pty.Setsize`, then `terminal.Resize`. Hidden sessions are also resized to the current pane size, so switching to one doesn't trigger a reflow.
6. **Exit.** `cmd.Wait()` in a goroutine produces a `SessionExited{code}` event. The last screen stays visible in a dimmed style with "Session ended (code N) · ⏎ resume · x close".

## VT emulator requirements (spike acceptance)

The emulator must handle what Claude Code (Ink/React) actually emits:

- SGR: 16, 256, and truecolor, bold, dim, italic, underline, inverse, strikethrough
- Cursor movement, save/restore, show/hide, and erase-in-line/display
- Scroll regions, insert/delete lines
- Alt screen (`?1049h/l`), bracketed paste (`?2004h`), focus events (`?1004h`) if requested
- Unicode: wide characters (CJK and emoji at width 2), combining characters, and box drawing
- OSC 0/2 window title (shown in the workspace header). OSC 8 hyperlinks are nice to have.
- Synchronized output (`?2026h/l`). Honoring it avoids tearing during Ink's full redraws.
- **Terminal query replies.** The emulator must answer the queries Claude Code sends, by writing the response back to the PTY master: DA1/DA2 (`CSI c`, `CSI > c`), DSR cursor position (`CSI 6 n`), DECRQM mode queries (`CSI ? Ps $ p`), kitty keyboard query (`CSI ? u`), and OSC 10/11 foreground/background color queries (used for light/dark theme detection). Unanswered queries can stall startup or cause wrong capability detection.
- **Keyboard protocol.** If Claude Code enables the kitty keyboard protocol or `modifyOtherKeys`, the encoder must emit the matching sequences (e.g. Shift+Enter). This relies on the outer terminal reporting those keys to Bubble Tea, so Grimoire uses Bubble Tea v2 keyboard enhancements.
- Mouse reporting modes. Forwarding mouse events is **not** required for the MVP (Q-03).
- Scrollback buffer for Grimoire's own scroll view (prefix + `[`, à la tmux copy mode) is **M2 stretch**.

Candidates are evaluated in M0: `charm.land/cvt` (successor of `charmbracelet/x/vt`), `hinshun/vt10x`. See [M0-report](../roadmap/M0-report.md) for the gaps found in cvt and the workarounds. If neither passes, the fallback is to vendor and extend one of them ([Q-01](../open-questions.md)).

## Rendering cost

- A redraw costs roughly the pane size in cells (around 100×40 = 4k cells). Merging style runs keeps it cheap.
- Only the visible pane renders. Throttle to `fps` and skip frames when nothing is dirty.
- Bubble Tea's own renderer diffs lines. Make sure no other part of the UI re-renders every tick. Tick-driven redraws must be limited to the terminal pane.

## Session switching

- The `SessionManager` keeps `map[sessionID]*LiveSession`. Switching only changes which session the TUI snapshots. Nothing is detached or killed.
- Switching clears the visible session's "unseen output" badge. Background sessions that produce output get a `•` badge in the sidebar.

## Git worktree lifecycle

**Create** (on task start):

```bash
git -C <repo> fetch --quiet origin            # optional, configurable; never blocks if offline
git -C <repo> worktree add -b <branch> <worktree_root>/<env>/<KEY> <base>
```

- If the branch already exists, Grimoire uses `git worktree add <path> <branch>`.
- If the path already exists and is a valid worktree for this repo, Grimoire reuses it.
- `setup` commands from `project.yaml` are offered (approval required) and run in a separate PTY shown in the Terminal tab before Claude starts. That makes them visible and interruptible.

**Remove** (only after explicit approval, see journey J5):

```bash
git -C <repo> worktree remove <path>          # fails if dirty → show status, offer force with 2nd confirm
git -C <repo> branch -d <branch>              # separate confirm; -D never offered by default
```

**Known worktree caveat:** untracked or ignored files in the main checkout, such as `CLAUDE.local.md`, `.claude/settings.local.json`, and `.env`, **don't appear in worktrees** ([Q-06](../open-questions.md)).

## Lifecycle & persistence

| Event | Action |
|---|---|
| Start | Write `sessions/<id>.yaml` (`starting`), spawn, set `running` on first output |
| Hook event | Update activity state; touch `last_activity_at` (debounced writes, ≤ 1/5s) |
| Child exits | `exited`/`crashed` + exit code |
| Grimoire quit | Confirm → SIGHUP → wait `terminate_timeout` → SIGTERM → SIGKILL. Mark `suspended`. |
| Grimoire crash | On next start, any session still `running` with a dead PID is marked `suspended` |
| Resume | New PTY with `claude --resume <id>` in the same cwd; same session id ([ADR-0010](../decisions/0010-session-lifetime-and-resume.md)) |

## Safety

- Never more than one live session per task. Starting a second shows the existing one.
- Before removing a worktree, check `git status --porcelain` and confirm there's no live session running in it.
- Kill the whole child process group on terminate (`Setpgid` + negative-PID signal), so stray subprocesses Claude started don't survive.
