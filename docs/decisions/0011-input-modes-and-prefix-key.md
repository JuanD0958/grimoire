# ADR-0011: NAV/TERM input modes with a configurable prefix key

- **Status:** Accepted (default `Ctrl+]` validated in M0)
- **Date:** 2026-12-04

## Context
Single-letter shortcuts (`t`, `w`, `f`, `q`) would collide with typing into Claude Code. Claude Code also has many Ctrl/Esc bindings of its own.

## Decision
There are two modes. **NAV** is the Grimoire UI, with single-key shortcuts. **TERM** sends every key to the PTY except the **prefix key** (default `Ctrl+]`, configurable). Prefix + key runs Grimoire actions (Esc → NAV, n/p switch session, z zoom, …). Pressing the prefix twice sends it literally. The status bar always shows the current mode.

## Consequences
- Claude Code's native keyboard experience is fully preserved.
- Users learn one chord, the same way tmux users do.
- `Esc` alone **must** reach Claude in TERM mode, because Claude uses it to interrupt.
