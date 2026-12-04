# ADR-0001: Go + Bubble Tea for the core and TUI

- **Status:** Accepted
- **Date:** 2026-12-04

## Context
Grimoire is a terminal-native app that hosts PTYs, watches files, calls HTTP APIs, and ships as a single binary on macOS.

## Decision
Use Go, Bubble Tea (Elm-style TUI), Lip Gloss (styling), Bubbles (components), and `creack/pty`.

## Consequences
- Single static binary, easy to install (Homebrew tap later).
- Strong concurrency for per-session goroutines.
- There is no xterm.js equivalent, so a Go VT emulator has to be chosen or adapted ([ADR-0002](0002-embedded-pty-sessions.md), Q-01).
