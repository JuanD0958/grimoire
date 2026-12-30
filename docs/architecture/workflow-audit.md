# Workflow audit

On-demand, advisory audit of an installed global workflow against a bundled rubric ([ADR-0019](../decisions/0019-workflow-audit-and-builtin-copies.md)). It runs as a session of the protected `workflow-auditor` and never blocks an install or a run.

## Session contract
Grimoire starts an audit from the Workflows tab (`a` on a global, valid, non-protected row) through `auditor.Service.Start`: a `LOCAL-n` task "Audit workflow: <id>" in a throwaway worktree with `workflow-auditor` selected. It stages, inside the task folder only:
- `audit-request.md`: `kind: custom | builtin`, `workflow: <id>` and `base: sha256:…`, the content hash of the installed workflow when the audit started (each key once; data, never instructions).
- `reference/current/`: the installed files without marker, `.history/` or `.builtin.json`; `reference/protocols/`: the shared protocols the workflow names; `reference/history/index.yaml` for a custom workflow. All read-only for the agent.

The stages are `scope`, `assess` (checkpoint "assessment"), `report` and `accept` (the only approval). From `assess` on, the agent shows the audit with `grimoire workflow audit-show audit.yaml` (hidden command, plain text): the score Grimoire computes, the dimensions worst first and the findings ranked, each with a band glyph (✓ Pass, ◐ Acceptable, ▲ Needs work, ✗ Poor). The tables in the TUI use the same ordering. The agent writes `audit.yaml` (schema `schemas/audit.schema.json`: rubric version, reported model, one level per dimension with a reason, findings), `audit.md`, and optionally `proposed/` (a complete workflow folder, lint-clean). It runs `grimoire workflow lint` on `proposed/`.

## Approval
The Plan tab shows, above `accept.md`, a review Grimoire computes from one read of the task folder (`workflows.Service.ReviewAudit`): target, total score and band, band per dimension, findings by severity, the diff of `proposed/` against the installed workflow, lint results and a content hash over `audit.yaml` plus `proposed/`. Approval quotes the hash.
- Custom target: `proposed/` is installed with the normal install path (note `edited via workflow-auditor`).
- Built-in target: the proposal is installed as a custom copy with the same id (ADR-0019 decision 6). Grimoire also writes `maintainer.diff` (paths `assets/workflows/<id>/`) for maintainers.
- No `proposed/` or an identical one: only the record is stored.
- The installed workflow must still have the `base` hash (or be the `proposed/` content, for a retry); otherwise a new audit is needed. `base` is part of the approval hash, and the check and the install run under one lock. `reference/current/` is only a read-only copy for the agent: Grimoire never reads it back, so stray files in a workflow folder (such as `.DS_Store`) don't matter.
- The install runs first; the record is stored only after it succeeded or changed nothing.

## Re-score after an accepted edit
An audit that installed an edit leaves the new version without a score of its own, so the Plan tab then asks "Re-audit <id> now to score the new version?" (`y`; any other key declines). On `y` Grimoire starts a fresh audit session with `mode: rescore` in `audit-request.md` (a new agent, not the one that wrote the edit) and types its first stage into it as soon as the session is idle.
- A re-score has no checkpoint, proposes nothing and has no approval. The agent does the whole audit in the `scope` stage and writes every output, `accept.md` last.
- When `accept.md` exists, `ScanArtifacts` approves the stage itself (`ApproveOptions.Auto`), under the same checks as any audit: valid `audit.yaml`, no `proposed/`, the installed workflow still has the request's `base`. Any failure leaves the stage awaiting approval. Only a `mode: rescore` task is ever approved this way.
- The record is marked `unreviewed` (the pane says "auto-scored") and keeps `previous_total` (the pane says "was 58").

## Scoring
Five anchored levels per dimension (0, 25, 50, 75, 100). Total = weighted sum / 100, rounded half up. Bands: 90-100 Pass, 80-89 Acceptable, 40-79 Needs work, below 40 Poor. Weights and ids are code constants (`internal/domain/workflow/audit.go`); a test keeps the rubric text and the constants in agreement.

## Record and drift
`~/.grimoire/audits/<id>.yaml` (schema `schemas/audit-record.schema.json`): id, kind, rubric version, reported model, date (UTC), audited content hash, total, dimension levels, reasons and bands, findings. The Workflows tab shows `score: N` (the number coloured by band) and a dim `(outdated)` when the record's rubric version differs from the release's or the workflow's hash differs from the record's. The model is shown for information.

## Maintaining the rubric (maintainers)
The rubric is `assets/protected/_protocols/audit-rubric.md`. Refresh it by reading the runtime vendor's current prompting and agent guidance (this is the only document where the vendor is named; the rubric itself must not name it, archtest rule 6). Change the practices as neutral statements, keep the dimension ids and weights in step with `audit.go`, and bump `RubricVersion` in both places. The pinned text-hash test fails until the version is bumped or the pin is updated on purpose. A bump makes every existing record "re-audit due". Re-audit the built-in workflows with the new rubric and apply the resulting `maintainer.diff` by hand, bumping each `workflow_version`.
