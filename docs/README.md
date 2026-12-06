# Grimoire Documentation

Grimoire is a local-first, terminal-native command center for AI-assisted software development. You launch it with `grimoire`. Inside one TUI you browse tickets, open real Claude Code sessions (embedded PTYs, one git worktree per ticket), and drive them through declarative workflows.

These docs and the ADRs are the source of truth.

## Reading order

| # | Document | Purpose |
|---|---|---|
| 1 | [product/vision.md](product/vision.md) | What Grimoire is, principles, scope, non-goals |
| 2 | [product/domain-model.md](product/domain-model.md) | Core concepts and how they relate |
| 3 | [product/user-journeys.md](product/user-journeys.md) | The ticket-to-session journey and secondary flows |
| 4 | [product/tui-spec.md](product/tui-spec.md) | Layout, navigation, input modes, keybindings, visual identity |
| 5 | [architecture/overview.md](architecture/overview.md) | Layers, packages, dependency rules, process model |
| 6 | [architecture/filesystem-layout.md](architecture/filesystem-layout.md) | `~/.grimoire` and `<repo>/.grimoire`, with file schemas |
| 7 | [architecture/session-runtime.md](architecture/session-runtime.md) | PTY, VT emulation, worktrees, session lifecycle |
| 8 | [architecture/claude-adapter.md](architecture/claude-adapter.md) | How Claude Code is launched, configured, and observed |
| 9 | [architecture/workflow-engine.md](architecture/workflow-engine.md) | Workflow definitions, overrides, task state, skill generation |
| 10 | [architecture/integrations.md](architecture/integrations.md) | Jira, Linear, GitHub, credentials |
| 11 | [architecture/plugin-intelligence.md](architecture/plugin-intelligence.md) | Marketplace discovery, recommendations, approved install |
| 12 | [architecture/security.md](architecture/security.md) | Security and safety requirements |
| 13 | [decisions/](decisions/) | Architecture Decision Records (ADRs) |
| 14 | [roadmap/roadmap.md](roadmap/roadmap.md) | Milestones M0–M8 with acceptance criteria |
| 15 | [open-questions.md](open-questions.md) | Unresolved items. Do not silently turn these into assumptions |
| 16 | [research/workflow-comparison.md](research/workflow-comparison.md) | Grimoire workflows vs SkillFramework, Spec Framework and Claude Code workflow plugins |
| 17 | [research/custom-skills.md](research/custom-skills.md) | Custom and third-party skills per workflow and session (researched, not scheduled) |
| 18 | [backlog/improvements.md](backlog/improvements.md) | Improvement ideas from research, ranked by value (not scheduled) |

## Conventions

- **ADRs** live in `decisions/NNNN-title.md`. Status is `Proposed`, `Accepted`, or `Superseded by NNNN`. Any change to a confirmed decision needs a new ADR.
- **Milestones** live in `roadmap/`. Each has a goal, scope, out-of-scope list, tasks, and acceptance criteria. A milestone is done only when all of its acceptance criteria pass on a real macOS machine.
- **Backlog** (`backlog/`) holds ranked, unscheduled ideas. Moving an item into the roadmap needs a milestone, plus an ADR if it changes a decision.
- **Open questions** get an ID (`Q-NN`). When one is answered, record the answer, and if it is architectural, link the ADR that captures it.
