# ADR-0003: Filesystem-only persistence (no SQLite)

- **Status:** Accepted
- **Date:** 2026-12-04

## Context
The main spec forbids a database. The UI appendix proposed SQLite for session metadata.

## Decision
All persistent state is YAML or Markdown on disk. Session metadata is one small YAML file per session under the task folder. Hook events are append-only JSONL under `~/.grimoire/runtime/`. Caches are JSON files.

## Consequences
- Everything can be inspected and edited by humans, and diffed.
- Needs atomic writes, a single-instance lock, and debounced updates.
- Listing across many tasks means scanning directories. That's fine at the expected scale (hundreds of tasks).
