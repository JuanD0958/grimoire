# ADR-0019: Workflow audit, the audit record and built-in custom copies

- **Status:** Proposed (2026-12-30), implemented by GRIMOIRE-115
- **Date:** 2026-12-30
- **Extends:** [ADR-0016](0016-custom-workflows-and-protected-creator.md) (custom workflows, protected creator, decision 6 on id collisions). No earlier decision is reversed.

## Context
The linter checks structure, not whether a workflow's instructions are good or still match current practice for the model they run on. Developers with custom workflows, users of the built-ins and the maintainers of the defaults all need an on-demand, advisory check that stays reproducible (Grimoire hosts sessions and does not call a model itself).

## Decision
1. **A second protected workflow, `workflow-auditor`,** built like the creator (embedded in `assets/protected/`, synced at every start, refused by every override, copy and update path). `workflow.ProtectedIDs()` lists both ids. A session of it audits one installed global workflow against a bundled, versioned rubric protocol (`audit-rubric`) and writes `audit.yaml` plus a proposed edit into the task folder.
2. **The rubric is curated by hand and versioned.** No live fetch of vendor documentation. It states practices without naming the runtime vendor (archtest rule 6). A release that changes the rubric bumps its version, which makes every record "re-audit due". `docs/architecture/workflow-audit.md` explains how a maintainer refreshes it.
3. **Grimoire does the arithmetic.** The session reports one of five anchored levels per dimension; Grimoire computes the total and every band. The file has no score field.
4. **Draft-then-approve, like the creator.** Approving the auditor's `accept` stage quotes the hash of `audit.yaml` plus `proposed/`. Grimoire installs the proposal first (the custom install path, with lint gate, history and in-flight warnings), then stores the record. Nothing is written without that approval. Findings never block anything.
5. **The audit record lives under the home,** `~/.grimoire/audits/<id>.yaml`, one per workflow id, written only by Grimoire, schema-validated and atomic. It is outside the workflow folder, so it never changes the workflow hash, the marker or `.history/`. A re-audit is due when the rubric version or the workflow's content hash differs from the record. The reported model is shown for information only.
6. **A built-in's accepted edit becomes a custom copy with the same id.** This relaxes decision 6 of ADR-0016 for exactly one path: install normally refuses built-in ids and unmarked folders. The copy path accepts a seeded built-in folder of this release's id set, moves it to `~/.grimoire/workflows/.backup/`, records it as the first history entry, writes the custom marker and stamps the next patch version. From then on the existing rules apply: the clash notice shows, `U` and seeding skip it, and the original is restorable from the history. Creating a new workflow with a built-in id is still refused.
7. **Maintainers get a diff file.** For a built-in target Grimoire writes `maintainer.diff` (paths under `assets/workflows/<id>/`) into the task folder; the maintainer applies it by hand and bumps `workflow_version`. Grimoire never writes to a repository for this.

8. **Re-score after an accepted edit, stored without a review.** An audit that installs an edit offers a re-score (a fresh audit session, `mode: rescore`). It proposes nothing and installs nothing, so Grimoire stores its record itself once the report is written, without a checkpoint or an approval; the approval exists to bind what is installed, and nothing is. The record is flagged `unreviewed` and keeps the previous total. The advisory-only rule is why this is acceptable: a wrong score costs one more audit.

## Alternatives considered
- **A new id for the copy** (`<id>-custom`): needs no install change, but the audited workflow would not be the one that runs.
- **The record inside the workflow folder:** changes the hash, collides with the allowlist and `.history/`, and can't live in an embedded built-in.
- **Scheduled or automatic audits, live fetch of best practices:** out of scope (non-reproducible, needs the network).

## Consequences
- A user who accepts a built-in's edit stops receiving built-in updates for that id (the accept review says so).
- Rubric upkeep is a manual maintainer task, tied to releases.
- The self-reported model name cannot be verified.
