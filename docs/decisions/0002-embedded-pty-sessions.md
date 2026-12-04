# ADR-0002: Claude Code runs in embedded PTYs inside the TUI

- **Status:** Accepted
- **Date:** 2026-12-04
- **Supersedes:** `idea.md` §5.5 ("open a new terminal window")

## Context
`idea.md` described two models: launching Claude Code in an external terminal window, or hosting it inside the TUI with switchable background sessions. The product owner wants the munder-difflin feel: open Grimoire and have the Claude sessions live *inside* it. munder-difflin does this with node-pty + xterm.js in Electron.

## Decision
Grimoire hosts each Claude Code session in a PTY (`creack/pty`). Output goes through an in-process VT emulator, and the visible session's screen buffer is rendered inside the Bubble Tea layout. Keys are routed to the PTY in TERM mode ([ADR-0011](0011-input-modes-and-prefix-key.md)). This ships in the MVP, from the start.

## Alternatives considered
- **External windows:** simple and full-fidelity, but it isn't the product experience the owner wants.
- **tmux delegation:** robust, but it adds a dependency and its own UX layer, and gives less control over layout.

## Consequences
- This is the highest technical risk. M0 must prove fidelity with real Claude Code before M1 starts.
- Grimoire is responsible for key encoding, resize, rendering performance, and later scrollback/copy mode.
- If M0 fails, fall back to tmux delegation behind the same `SessionManager` interface (needs a new ADR).
