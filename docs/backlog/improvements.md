# Improvement backlog

- **Updated:** 2026-12-07
- **What this is:** improvement ideas that came out of research, ranked from most to least valuable. **Nothing here is scheduled.** To schedule an item, write an ADR if it changes a decision, add a roadmap milestone, and then update the item's status here.
- **Sources:** [workflow-comparison.md](../research/workflow-comparison.md) (gaps G1–G8), [custom-skills.md](../research/custom-skills.md) (steps 1–4, open points S-1–S-4)

## How items are ranked

The main ranking is **value**: how much better a typical Grimoire user's day gets. When two items are about as valuable, the cheaper one goes first. **Effort** is a rough size: XS = workflow instructions only, S = a few days, M = about a milestone task group, L = a milestone or more.

## Ranked list

| # | Idea | Value | Effort | Source | Needs first | Status |
|---|---|---|---|---|---|---|
| 1 | **Living specs.** An optional `archive` step merges a task's approved requirements into `.grimoire/specs/<capability>.md` using delta semantics (ADDED/MODIFIED/REMOVED). The `context` and `spec` stages read those specs. In repos that already have a Spec Framework folder, writing there is opt-in. | High | M–L | G1 | ADR-0015 (accepted 2026-12-07) | Scheduled (M9) |
| 2 | **Per-task subagent execution in `implementation`.** Big plans run each task in a fresh subagent with a short spec and quality check, tick `plan.md` after each task, and keep the deviation checkpoint mandatory. Configured with `execution: inline \| per-task-subagent`. | High (big tickets) | M | G2 | — | Idea |
| 3 | **Workflows bundle their own skills.** Add `<workflow>/skills/` plus `skills.preload` in `workflow.yaml`, delivered through the existing generated plugin as `/grimoire:<name>` and checked for name collisions. | Medium–High | S–M | custom-skills step 1 | Spike S-1 (namespace); passing the test of value in custom-skills.md | Idea |
| 4 | **Lint artifacts before approval.** A pure-Go check: every requirement has WHEN/THEN scenarios and stable IDs, and every plan task has `verifies:` IDs that together cover all scenarios. Runs when the user presses `a` and blocks approval if it finds errors. | Medium | S | G3 | — | Idea |
| 5 | **Parallel, scored review.** The `review` stage runs 3–4 focused reviewers (spec compliance, bugs, security, conventions) and keeps only findings with confidence ≥ 80, each with `file:line`. | Medium | XS–S | G4 | — | Idea |
| 6 | **Detect conflicting methodology plugins.** Preflight and Plugin Intelligence detect superpowers, SkillFramework or Spec Framework skills and folders, then warn the user or offer to turn them off for Grimoire sessions. Can also read `.planning/codebase/*.md` as repo memory. | Medium | S–M | Comparison, interop section | Spike S-2 (can a plugin be turned on or off for one session?) | Idea |
| 7 | **`small-change` workflow:** context (with a checkpoint) → implementation → verification, with no spec. Triage can recommend it for tiny tickets. | Medium | XS–S | G5 | — | Done (GRIMOIRE-13) |
| 8 | **Personal and repo skill libraries plus a session picker.** Skills live in `~/.grimoire/skills/` and `<repo>/.grimoire/skills/`. A picker at session start shows the workflow's preloaded skills already checked. The chosen set and content hashes are saved in the session YAML so resume rebuilds it. **Ships together with #9.** | Medium | M | custom-skills step 2 | #3; S-4 (plugin dir per skill-set hash) | Idea |
| 9 | **Inspect and approve library skills on first load.** Show the skill's files with bundled scripts flagged. The approval is pinned to the content hash, so a changed skill needs approval again. | Medium (needed for #8 to be safe) | S | custom-skills step 3 | #8 | Idea |
| 10 | **Tests-first rule** in `software-development/implementation`: for each task, write or adjust the test first and confirm it fails for the right reason. | Low–Medium | XS | G6 | — | Idea |
| 11 | **Export spec and plan summaries to the PR description** so reviewers see them, without committing `.grimoire/`. | Low–Medium | S | G8 | Answer Q-14 | Idea |
| 12 | **Git-sourced skills pinned to a commit**, installed by Grimoire. Build only if people ask for it. | Low | M | custom-skills step 4 | #8, #9 | Idea |
| 13 | **Support coding agents other than Claude Code** through the existing session-runtime adapter. | Low (for now) | L | G7 | A real demand signal | Idea |
| 14 | **Per-stage model selection.** An optional `model:` on a stage in `stage.yaml` (with a workflow-level default), so cheap stages use a cheaper model and the merge or review stages use a stronger one. Today the only control is the global `runtime.claude.extra_args`. | Medium | S–M | LOCAL-5 context | Check how the runtime adapter can set a model per stage or session | Idea |
| 15 | **Verify against living specs.** `verification` also checks that the unchanged requirements of the touched capabilities still hold, not only the task's own scenarios. | Medium | S | LOCAL-5 context (idea D) | #1 | Idea |
| 16 | **Lint for living specs.** A pure-Go check: unique requirement names, every requirement has WHEN/THEN scenarios, index matches the files, and a delta check that rejects a merge naming an unknown requirement. Could make cheaper models safe for the archive merge. Likely folded into #4. | Medium | S | LOCAL-5 context (idea I) | #1, #4 | Idea |
| 17 | **Archive drift check.** Before merging, compare each touched capability spec with the code it cites and flag requirements that no longer match. | Medium | M | LOCAL-5 context (idea E) | #1; a spike on how to cite code stably | Idea |
| 18 | **Seed living specs from existing code.** An optional one-time action that drafts capability specs and the index from the repo, so early tasks don't meet an empty `specs/`. | Medium | M | LOCAL-5 context (idea F) | #1 | Idea |
| 19 | **Archive for `bug-fix`** (and `technical-investigation` if useful) when a fix changes documented behavior. | Low–Medium | S | LOCAL-5 context (idea L) | #1 | Idea |
| 20 | **Specs tab in the TUI.** List capabilities, view a spec, and see which tasks changed it. | Low–Medium | M | LOCAL-5 context (idea H) | #1 | Idea |

## Quick wins

Items that are cheap enough to do anytime, regardless of rank: **#5, #10** are mostly workflow-instruction changes (#7 is done), and **#4** is small and self-contained Go code.

## Spikes that unblock items

| Spike | Unblocks | Question |
|---|---|---|
| S-1 | #3, #8 | Does Claude Code accept a second `--plugin-dir`, so user skills could have their own prefix? |
| S-2 | #6 | Can the per-session `--settings` turn an installed plugin on or off (`enabledPlugins`)? |
| S-4 | #8 | Generated plugin directory per session vs per skill-set hash |

## Deliberately not on this list

Project-level roadmap planning, YOLO or auto modes, autonomous ralph-style loops, and "don't pause between tasks". Each contradicts Grimoire's human-approval principle (see [workflow-comparison.md](../research/workflow-comparison.md#recommendations-ordered)).

## Keeping this list current

- New research that yields ideas: add rows, re-rank, and link the source.
- Status values: `Idea` → `Scheduled (Mx)` → `Done (Mx)` or `Dropped (reason)`. Keep dropped rows so we don't discuss them again.
