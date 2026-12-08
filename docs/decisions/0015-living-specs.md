# ADR-0015: Living specs: a repo-level layer on top of per-task artifacts

- **Status:** Accepted (2026-12-07; decisions by the user in the LOCAL-5 context and spec stages)
- **Date:** 2026-12-07
- **Amends:** [ADR-0013](0013-spec-driven-hitl-workflows.md) (adds an optional stage and a read path to the stages; no earlier decision is reversed)

## Context
Until now every artifact is per task. `spec.md` is written, approved, implemented and then never read again, so the next ticket on the same area starts from zero (backlog #1, gap G1 in [workflow-comparison.md](../research/workflow-comparison.md)). Spec-driven tools solve this with specs that accumulate: each change proposes deltas against the current specs, and an archive step merges them.

## Decision
1. **Living specs live in `<repo>/.grimoire/specs/`**, one flat Markdown file per capability (`<capability>.md`, slug `^[a-z][a-z0-9-]*$`) plus `index.md` (one line per capability: summary, last task, date). They are private like the rest of `.grimoire/` (git-excluded, main checkout only). Requirements are identified by **name**; task ids (`R1`, `R1.S1`) stay task-scoped. Each requirement records the task that last changed it, and each file keeps a change log.
2. **A new optional stage `archive`** in `software-development` (skill `/grimoire:archive`, output `archive.md`, `approval: none`). It depends on `spec` **approved** (enforced by the hook gate) and `review` done (ordering). Stage order is `… review, feedback, archive`. It proposes a merge (ADDED, MODIFIED, REMOVED, RENAMED), stops at a checkpoint "merge", and writes only after the developer approves. Claude does the merge. Skipping is allowed.
3. **Reading side:** `context` lists the affected capabilities (from `index.md`); `spec` reads only those files, saves a baseline copy of each in the task folder, and writes every requirement with `Capability`, `Delta` (and `Was` for RENAMED).
4. **Integrity rules** live in the archive instructions: an unknown MODIFIED, REMOVED or RENAMED name stops the merge with nothing written; an ADDED name that already exists is an error; each file is re-read right before writing; a capability changed by another task since this one started is flagged at the checkpoint; re-runs are idempotent.
5. **External spec folder (opt-in):** an optional `project.yaml` field `specs.external_dir` (relative path inside the repo) is offered as a second target at the checkpoint. The default stays the private folder. Writing to the external folder needs an explicit yes, follows that folder's own layout, and leaves the files uncommitted. There is no auto-detection of known folders in this decision.
6. **Session access:** for tasks whose workflow has an `archive` stage, Grimoire creates the (empty) private `specs/` folder, passes it to the session as an extra directory, and names it, and the valid external folder, in the task context. Workflows without `archive` (`bug-fix`, `technical-investigation`, `ticket-triage`, a workflow with no stage state) get none of this, so read-only workflows gain no writable path. This is the only thing Grimoire itself writes there. (Narrowed on 2026-12-07 after review; the task spec said "every launch".)
7. **Nudge:** when the spec was approved but `archive` is pending or skipped, the Plan tab (after review) and the finish dialog show a dim, non-blocking reminder.
8. **Release:** `software-development` becomes workflow_version 2.1.0, delivered through the existing `U` / `A` flow. Other workflows are unchanged.

## Consequences
- Spec knowledge accumulates per repo, on one machine. Teams don't share it unless they use the external folder (committed) or a future export (Q-14, backlog #11).
- The merge quality depends on the model following the instructions. Grimoire can't gate writes made inside a stage; the "merge" checkpoint is the guard. A deterministic Go lint and delta check is a backlog follow-up (#16).
- The `spec` stage output changes shape (capability and delta fields) but keeps `R<n>` / `R<n>.S<m>` ids, so planning, verification and review are unchanged.
- Merge quality also depends on the model. Use a mid-tier model or better for `archive`; per-stage model selection is backlog #14. A spec approved before 2.1.0 has no `Capability`/`Delta` fields, so `archive` proposes them and asks at the checkpoint.
- Parallel tasks share one `specs/` folder in the main checkout; the concurrent-change warning and the re-read before writing narrow the race but are not a lock.

## Not decided here
Verification against living specs, drift checks, seeding specs from code, a Specs tab, archive for other workflows, per-stage model selection and auto-detection of external spec folders are backlog items #6 and #14–#20.
