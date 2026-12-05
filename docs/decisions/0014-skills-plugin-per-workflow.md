# ADR-0014: Skills plugin per environment **and workflow**

- **Status:** Accepted (2026-12-04)
- **Date:** 2026-12-04
- **Amends:** [ADR-0005](0005-skills-via-generated-plugin.md)

## Context
ADR-0005 generated one `grimoire` plugin per environment. With workflows chosen per ticket type (ADR-0013), two tasks in one environment can use different workflows at the same time; both define skills like `/grimoire:plan`, so the second launch overwrote the first session's skills.

## Decision
Generate the plugin at `~/.grimoire/runtime/claude/<env>/<workflow-id>/grimoire/` and pass that directory with `--plugin-dir`. The plugin name stays `grimoire`, so skills keep the `/grimoire:<skill>` form.

## Consequences
- Concurrent sessions in one environment can use different workflows safely.
- Old `runtime/claude/<env>/grimoire/` folders are unused (runtime state; safe to delete).
