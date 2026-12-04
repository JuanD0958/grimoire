# ADR-0007: macOS first; Windows later only if cheap

- **Status:** Accepted
- **Date:** 2026-12-04

## Decision
The MVP targets macOS (Apple Silicon and Intel). Development and acceptance testing happen on macOS. Code goes through OS-neutral ports (`ProcessHost`, `Secrets`) so that Linux comes almost for free. Windows (ConPTY, file permissions in place of 0600, path rules) is deferred. If it turns out to complicate the codebase much, Windows becomes a separate app.

## Consequences
- Don't litter the code with `runtime.GOOS` branches. Put OS specifics behind build-tagged adapter files.
- CI runs on `macos-latest` (plus `ubuntu-latest` for core packages).
- The current dev machine (Windows) needs WSL2 or a Mac for running Grimoire itself. Pure domain/app packages can still be developed and tested anywhere.
