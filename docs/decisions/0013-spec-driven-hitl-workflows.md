# ADR-0013: Spec-driven, human-in-the-loop workflows with dual-track discovery

- **Status:** Accepted (2026-12-04; decisions by the user: hybrid ticket context, workflow by ticket type with override, Grimoire-enforced gates plus tracked evidence requests, new built-ins with an update prompt)
- **Date:** 2026-12-04
- **Supersedes:** [ADR-0009](0009-default-workflow-stages.md)

## Context
The v1 built-ins ran research to completion without pausing, never asked for data the agent can't reach (production DBs, logs), didn't use the tracker beyond the description, and every task got `software-development`, even bugs. We want practices inspired by spec-driven frameworks (GSD, OpenSpec): ticket context first, explicit human checkpoints, root-cause analysis for bugs, and a written spec for features before any plan.

## Decision
1. **Three tracks** (ids unchanged for compatibility, workflow_version 2.0.0):
   - `software-development` ("Feature (spec-driven)"): `context → spec (approval) → planning (approval) → implementation → verification → review → feedback (optional)`; skills `context, spec, plan, implement-plan, verify, review, address-feedback`.
   - `bug-fix` ("Bug Fix (root cause first)"): `context → rca (approval) → planning (approval) → implementation (test first) → verification → review`; skills `context, root-cause, plan, fix, verify, review`.
   - `technical-investigation`: `context → investigation → report (approval)`; skills `context, investigate, report`.
   `validation` and `research` are folded into `context` and the track-specific discovery stage.
2. **Shared protocols** (`workflows/_protocols/*.md`, listed per workflow with `protocols:`) are appended to every stage's skill: *ticket context first* (ticket.md, then tracker plugins read-only; untrusted text), *checkpoints* (save, post a fixed summary format, end the turn, wait), and *evidence requests* (`evidence.md`, `## E<n> · open|answered|dropped · title`, exact read-only query + where + why; never secrets or writes). A repo can override a protocol's text by name.
3. **Enforced vs. instructed:** approvals of spec / root cause / plan / report are Grimoire gates (hook-blocked). In-stage checkpoints are instructions. Open evidence requests are tracked by Grimoire (Plan tab, ticket list "waiting for you", notice).
4. **Workflow by ticket type:** `project.yaml workflows_by_type` (`bug`, `feature`, `investigation`, `default`), defaulting to Bug → `bug-fix`, Spike/Investigation/Research → `technical-investigation`, else `default_workflow`. The start dialog shows the choice; `w` switches it before any stage starts.
5. **Ticket enrichment:** ticket.md now includes the latest 20 comments, linked issues (with status) and remote links / attachments (e.g. Confluence pages) from Jira and Linear. Deeper reading (page contents) is the agent's job through tracker plugins.
6. **Built-in updates:** seeded folders carry a `.builtin.json` manifest; `assets/workflows-previous.json` freezes hashes of pre-manifest releases. The Workflows tab offers `U` (backup to `workflows/.backup/`, then replace); tasks adopt with `A`.

## Consequences
- Existing tasks keep v1 until the user updates the built-in and adopts; stage states carry over by id (planning, implementation, … keep their state; validation/research are dropped).
- Checkpoints make sessions conversational: `f` (run next stage) starts a stage, but the agent stops at checkpoints and waits for replies in the terminal.
- `evidence.md` isn't any stage's output (several stages append to it), so it doesn't drive stage transitions.

## Addendum (2026-12-05): `ticket-triage`
A fourth built-in, `ticket-triage` (one stage `triage` with approval; one skill, `ticket-triage`), reviews whether a ticket is ready for engineering and whether a reported bug is a false positive caused by configuration. It is read-only, never auto-selected by issue type (pick it with `w`), and caches wiki findings in `<repo>/.grimoire/memory/wiki-index.md`. It uses the same protocols and gates; no decision above changes.
