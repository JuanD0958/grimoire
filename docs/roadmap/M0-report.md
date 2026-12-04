# M0 Report: Spikes

- **Status:** In progress. Spike B is complete (19/19). Spike A's automated checks pass; the interactive fidelity checklist still needs a human run (see [How to finish Spike A](#how-to-finish-spike-a)).
- **Date:** 2026-12-04
- **Machine:** macOS (Apple Silicon), Go 1.26.10, git 2.50.1
- **Claude Code:** `2.1.326`. This is the proposed **minimum supported version**: the version every check below ran against.

## Spike A: Embedded terminal fidelity

Code: [`spikes/ptypane`](../../spikes/ptypane/main.go). Bubble Tea **v2.2.0**, Lip Gloss v2.1.1, `creack/pty` v1.1.24, emulator **`charm.land/cvt` v1.0.0**.

### Emulator choice (Q-01)

`charmbracelet/x/vt` is **deprecated** in favor of `charm.land/cvt` (same codebase, maintained, v1.0.0). cvt is candidate #1. It already provides most of what [session-runtime.md](../architecture/session-runtime.md) asked Grimoire to build:

| Need | cvt v1.0.0 | Spike action |
|---|---|---|
| Key encoding for current modes (cursor keys, Alt, Ctrl, F-keys) | `SendKey` | used as-is |
| Bracketed paste | `Paste` (bracketed only when the program enabled `?2004`) | used as-is |
| Query replies (DSR, DA1, DA2, DECRQM) | answered through `Read()`; the pipe **must** be drained | `io.Copy(ptmx, emu)` |
| OSC 10/11 color queries | answered **only if a default color is set** | seed defaults, then update from the outer terminal (`tea.RequestBackgroundColor`) |
| Synchronized output `?2026` | mode is stored, but DECRQM reports `0` (not recognized) | custom DECRQM handler reports support; renderer skips snapshots inside a sync frame (100 ms timeout) |
| Kitty keyboard / CSI u / modifyOtherKeys | **not supported** (TODO in cvt) | Shift+Enter is sent as `ESC CR` (what Claude Code's `/terminal-setup` uses) |
| Wide chars, emoji, box drawing | ok (verified headless) | none |
| Title (OSC 0/2) | callback | shown in status |

### What Claude Code emits at startup (recorded)

Captured with `ptypane -snapshot 8s -record`: `?2026h/l` (sync output), `?2004h` (bracketed paste), `?1004h` (focus events), `?2031h` (theme-change notifications), `CSI ? u` + `CSI > 5 u` (kitty keyboard query + push; no reply from cvt, so legacy keys are used), `CSI > 0 q` (XTVERSION, unanswered), `OSC 11 ;?` (answered after the fix), `OSC 7501 ;?` (unanswered), OSC 8 hyperlinks, mouse modes reset.

Claude rendered its startup screen correctly inside the emulator (first output ~1.3 s).

### Automated results

- [x] Box drawing, CJK, and emoji align (headless render)
- [x] DSR, DA1, DA2, DECRQM, OSC 10, OSC 11 replies (`go run ./ptypane -snapshot 5s -- python3 -I ptypane/queryprobe.py`)
- [x] DECRQM `?2026` reports supported after the spike patch
- [x] Claude Code startup screen renders inside cvt (trust dialog, colors, hyperlink)

### Interactive checklist (human run required)

Copied from [M0-spikes.md](M0-spikes.md). Fill in after running `go run ./ptypane` from `spikes/`:

- [ ] Startup screen renders correctly (colors, box drawing, logo)
- [ ] Typing, multi-line input (Shift+Enter or `\` newline), and history navigation
- [ ] `/` slash-command menu opens, filters, selects
- [ ] Permission prompt appears and can be answered with arrows + Enter
- [ ] `Esc` interrupts a running response
- [ ] Streaming output with spinner and no tearing (status bar `sync` counter increases)
- [ ] Paste of 200 lines works (bracketed paste)
- [ ] Resize while streaming doesn't corrupt layout
- [ ] Emoji / CJK / box drawing align correctly
- [ ] Running `vim` and `htop` in a plain shell PTY works (`go run ./ptypane -- vim`)
- [ ] CPU: < 3% idle, < 25% while streaming at 30 fps (`top -pid $(pgrep ptypane)`)
- [ ] Prefix key candidates (`-prefix ctrl+]`, `ctrl+\`, `ctrl+space`) don't collide with Claude Code bindings (Q-02)
- [ ] Shift+Enter inserts a newline (via the `ESC CR` mapping); try in Ghostty/iTerm2 **and** Terminal.app

## Spike B: Claude Code CLI contract: 19/19 pass

Code: [`spikes/clicontract/run.sh`](../../spikes/clicontract/run.sh) (headless `claude -p`, Haiku), hook bridge [`spikes/hookbridge`](../../spikes/hookbridge/main.go), hand-written plugin [`spikes/clicontract/plugin/grimoire`](../../spikes/clicontract/plugin/grimoire). Real payloads: [`spikes/hooks/samples/`](../../spikes/hooks/samples/).

| # | Check | Result |
|---|---|---|
| B1 | `--session-id` sets the id (transcript `projects/*/<id>.jsonl`); `--resume <id>` restores the conversation | ✅ |
| B2 | `--plugin-dir` loads plugin `grimoire`; `/grimoire:research` runs | ✅ |
| B2 | Skill writes into the main-repo task folder from the worktree cwd via `--add-dir` + **system-prompt reference** (Q-10) | ✅ (with `acceptEdits`; interactive prompt behavior still to observe) |
| B2 | Hooks `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `Stop`, `SessionEnd` fire, using an **absolute-path** hook command | ✅ |
| B2 | Hook `session_id` == our `--session-id` | ✅ |
| B2 | `--settings` hooks **merge** with the project's `.claude/settings.json` hooks (both fire) | ✅ |
| B2 | Hook bridge in-process time < 50 ms | ✅ (max ~0.5 ms; process start not included) |
| B3 | `UserPromptSubmit` exit 2 **blocks** `/grimoire:implement-plan`; after approval it runs | ✅ (Claude shows "UserPromptSubmit operation blocked by hook: …") |
| B4 | Deny `Read(//abs/secrets.yaml)` blocks reading | ✅ |
| B4b | Single-slash `Read(/abs/…)` does **not** block: the secret leaked | ✅ confirms the doc fix was necessary |
| B5 | `--append-system-prompt-file` works; re-passing it on `--resume` keeps it | ✅ |
| B6 | Tracked `CLAUDE.md` loads in a worktree; main checkout's untracked `CLAUDE.local.md` does **not** (Q-06 confirmed) | ✅ |

Not covered headless (needs the interactive run): `Notification` hook payload, and whether `--add-dir` writes trigger a permission prompt in the default permission mode.

### Hook payload fields (2.1.326)

| Event | Fields |
|---|---|
| SessionStart | `session_id, cwd, transcript_path, hook_event_name, source` (`startup`) |
| UserPromptSubmit | `session_id, cwd, transcript_path, hook_event_name, permission_mode, prompt, prompt_id` |
| PreToolUse | `… tool_name, tool_input, tool_use_id, permission_mode, effort, prompt_id` |
| Stop | `… last_assistant_message, stop_hook_active, background_tasks, session_crons, permission_mode, effort` |
| SessionEnd | `… reason, prompt_id` |

## Surprises

1. **`x/vt` is deprecated → `charm.land/cvt`.** Update the docs.
2. **cvt gaps:** no kitty keyboard protocol, `?2026` not advertised, color queries unanswered without defaults. All three were worked around in about 40 lines of spike code. Worth upstream issues/PRs.
3. **Permission-rule path semantics:** `/x` is relative to the settings file; absolute needs `//x`. Verified: the single-slash form leaks the file.
4. **Trust dialog per new directory.** Claude Code asks "Do you trust this folder?" the first time it starts in a path. Each new worktree is a new path, so every new task shows the dialog once. Options: accept it (it shows inside the PTY and works), or ask the user once to trust `~/.grimoire/worktrees` if Claude supports parent-directory trust. Needs a decision → **Q-18**.
5. **Dev-environment pitfalls (this machine, not the product):** `CLAUDE_CONFIG_DIR=~/.claude-alt` is passed with a literal `~`, which Claude resolves against the cwd, creating a `~/` folder in the repo and missing the login in other directories. The global gitignore ignores `*.md`, so new Markdown files need `git add -f`. Grimoire should **expand a leading `~` in `CLAUDE_CONFIG_DIR`** before spawning Claude, or warn about it in onboarding.

## Decisions & updates

- ADR-0005 (generated plugin via `--plugin-dir`) → **Accepted**.
- ADR-0006 (hooks → JSONL) → **Accepted**.
- ADR-0002 and ADR-0011 stay **Proposed** until the interactive checklist passes.
- Q-06: confirmed (untracked local files are absent in worktrees). The answer stays open for M2.
- Q-10: **answered**. A system-prompt reference works with a per-env plugin.
- Q-01: leaning `charm.land/cvt` + small patches; final after the interactive run.
- Q-02: pending the interactive run.

## How to finish Spike A

```bash
cd spikes
export CLAUDE_CONFIG_DIR="$HOME/.claude-alt"   # only if you use a custom config dir
go run ./ptypane                    # claude in the pane; t = TERM mode, Ctrl+] Esc = NAV, q = quit
go run ./ptypane -- vim             # alt-screen sanity
go run ./ptypane -prefix 'ctrl+\'   # try other prefix candidates
```

Tick the checklist above and note anything broken. Go/no-go is decided from that.
