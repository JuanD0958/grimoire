# M0 — Spikes (de-risk before building)

> **Status: Done (Go), 2026-12-04.** Results in [M0-report.md](M0-report.md).

**Goal:** prove, with throwaway code in `spikes/`, that the two load-bearing assumptions hold:

1. Real Claude Code can be hosted inside a Bubble Tea pane with full fidelity.
2. The Claude Code CLI supports the launch, plugin, hook, and resume model in [claude-adapter.md](../architecture/claude-adapter.md).

**Timebox:** about 1 week. The output is a short report plus ADR updates, not production code.

## Spike A — Embedded terminal fidelity

Build `spikes/ptypane`: a Bubble Tea app with a fixed sidebar (20 cols) and a pane that runs `claude` in a PTY.

Tasks:
1. Integrate `creack/pty` + emulator candidate #1 (`charmbracelet/x/vt`), and render the cell grid with merged style runs.
2. Key encoding for TERM mode: printable, Enter, Backspace, Tab/Shift-Tab, arrows, Home/End, PgUp/PgDn, Ctrl-A..Z, Alt+key, Esc, F-keys, bracketed paste.
3. Resize propagation.
4. A prefix key to toggle a NAV mode where the sidebar takes the keys.
5. Repeat with candidate #2 (`hinshun/vt10x`) if #1 fails any check.

**Fidelity checklist** (run inside the pane with a real Claude Code session):

- [ ] Startup screen renders correctly (colors, box drawing, logo)
- [ ] Typing, multi-line input (Shift+Enter or `\` newline), and history navigation
- [ ] `/` slash-command menu opens, filters, selects
- [ ] Permission prompt appears and can be answered with arrows + Enter
- [ ] `Esc` interrupts a running response
- [ ] Streaming output with spinner and no tearing (check synchronized output)
- [ ] Paste of 200 lines works (bracketed paste)
- [ ] Resize while streaming doesn't corrupt layout
- [ ] Emoji / CJK / box drawing align correctly
- [ ] Running `vim` and `htop` in a plain shell PTY works (alt-screen sanity)
- [ ] Terminal queries are answered (DA1/DA2, DSR `CSI 6 n`, DECRQM, kitty `CSI ? u`, OSC 10/11): Claude starts without delay and picks the right light/dark theme
- [ ] Shift+Enter inserts a newline (kitty keyboard / modifyOtherKeys forwarding)
- [ ] CPU: < 3% idle, < 25% while streaming at 30 fps (M-series Mac)
- [ ] Candidate default prefix keys (`Ctrl+]`, `Ctrl+\`, `Ctrl+Space`) don't collide with Claude Code bindings

## Spike B — Claude Code CLI contract

Using a scratch repo, verify each item and **record the exact CLI version**:

- [ ] `--session-id <uuid>` makes Claude use that id, and `--resume <uuid>` restores the conversation in the same cwd
- [ ] `--plugin-dir <dir>` loads a hand-written plugin named `grimoire`, and `/grimoire:research` appears in the `/` menu
- [ ] `--settings <file>` with hooks-only content merges with user/project settings and doesn't replace them
- [ ] Hook payloads for `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `Stop`, `Notification`, `SessionEnd`: capture real samples into `spikes/hooks/samples/*.json`
- [ ] A `UserPromptSubmit` hook can block a `/grimoire:implement-plan` prompt and show a reason to the user
- [ ] `--add-dir` allows Claude to write into the main repo's `.grimoire/tasks/X/` from a worktree cwd (and whether it still prompts for permission)
- [ ] `--append-system-prompt-file` works in interactive mode and survives `--resume`
- [ ] Permission deny rules in `--settings` with the `//absolute/path` form block `Read` of a secrets file (and the single-slash form does not, confirming the path semantics)
- [ ] Hook commands written with an absolute binary path run correctly
- [ ] In a worktree, `CLAUDE.md` (tracked) loads, and `CLAUDE.local.md` from the main checkout doesn't (confirms Q-06)
- [ ] How skills can find the task folder: env var vs. absolute path vs. system-prompt reference (Q-10)

## Deliverables

- `docs/roadmap/M0-report.md`: results, chosen emulator, minimum Claude Code version, surprises.
- ADR-0002, 0005, 0006, 0011 updated from `Proposed` to `Accepted`, or superseded.
- Open questions Q-01, Q-02, Q-06, Q-10 answered.

## Go / No-go

- **Go:** every item in the fidelity checklist passes with one emulator, possibly after small patches.
- **No-go:** fall back to tmux-backed sessions behind the same `SessionManager` port, with a new ADR. The rest of the roadmap is unchanged.
