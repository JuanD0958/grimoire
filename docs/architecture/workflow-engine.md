# Workflow Engine

The engine **loads, merges, validates, and explains** workflows, tracks per-task stage state, and feeds the skill generator. It never runs any work itself: Claude Code does the work.

## Default workflow: `software-development`

Agreed stage set, merging both stage lists from `idea.md` ([ADR-0009](../decisions/0009-default-workflow-stages.md)):

| # | Stage id | Skill | Depends on | Output | Approval |
|---|---|---|---|---|---|
| 1 | `validation` | `/grimoire:validate` | — | `validation.md`, `questions.md` | — |
| 2 | `research` | `/grimoire:research` | validation (soft) | `research.md` | — |
| 3 | `planning` | `/grimoire:plan` | research | `plan.md` | **required after** |
| 4 | `implementation` | `/grimoire:implement-plan` | planning **approved** | `implementation.md` + code | — |
| 5 | `verification` | `/grimoire:verify` | implementation | `verification.md` | — |
| 6 | `review` | `/grimoire:review` | implementation | `review.md` | — |
| 7 | `feedback` | `/grimoire:address-feedback` | review | `feedback.md` | — (optional) |

`bug-fix` and `technical-investigation` are shipped as smaller variants. For example, `technical-investigation` = validation → research → report, with no implementation.

## Definition format

```text
software-development/
├── workflow.yaml
└── stages/
    └── <stage-id>/
        ├── stage.yaml
        ├── instructions.md
        └── template.md          # optional output artifact template
```

### `workflow.yaml`

```yaml
version: 1
id: software-development
name: Software Development
description: Ticket → research → approved plan → implementation → verification → review
workflow_version: 1.0.0
stages: [validation, research, planning, implementation, verification, review, feedback]
requires_capabilities: []          # e.g. [jira-read, github-pr] (informational in MVP; used by preflight/recommendations)
```

### `stage.yaml`

```yaml
version: 1
id: planning
name: Planning
skill: plan
description: Produce an implementation plan for the ticket based on research.
depends_on:
  - { stage: research, requires: done }        # requires: done | approved | present
inputs:  [ticket.md, research.md]
outputs: [plan.md]
approval: after                                # none | after
optional: false
```

## Repository overrides

`<repo>/.grimoire/workflows/<id>/workflow.yaml`:

```yaml
version: 1
extends: global:software-development     # explicit; omit for a purely local workflow
id: software-development                 # same id → shadows the global one in this env
overrides:
  stages:
    implementation:
      instructions: { mode: append, file: stages/implementation/extra.md }
    review:
      approval: after
  add_stages:
    - after: review
      dir: stages/security-review         # full stage dir (stage.yaml + instructions.md)
  remove_stages: [feedback]
```

### Merge rules (deterministic)

1. Load the base (`global:<id>`). A local workflow can only extend a **global** one: no chains, no local→local.
2. Apply `remove_stages`, then `overrides.stages` (field-level replace, with `instructions` supporting `replace | append | prepend`), then `add_stages` in declaration order.
3. Validate the result:
   - JSON Schema passes for every file
   - the dependency graph is acyclic and every dependency refers to an existing stage
   - output artifact names are unique
   - skill names are unique and match `^[a-z][a-z0-9-]*$`
   - removing a stage doesn't break a dependency
4. Compute `resolved_hash` = SHA-256 of the canonical merged form.
5. Every field in the effective workflow carries a **provenance** tag (`global` / `local`). The **Effective workflow** view in the TUI shows these tags, together with the generated SKILL.md for each stage. That covers the "explain" requirement in `idea.md` §8.3.

Global files are never written to by override logic.

## Task stage state machine

```text
pending ──(skill prompt seen)──▶ in-progress ──(output written)──▶ done
                                       │                           ▲
                                       └──(output written, approval: after)──▶ awaiting-approval
awaiting-approval ──approve──▶ approved      awaiting-approval ──reject(+note)──▶ in-progress
any ──skip (optional stages only, user action)──▶ skipped
approved ──(artifact changed)──▶ approved (stale=true)   → UI warning, re-approve offered
```

- Dependency checks (`requires: approved`) are enforced at prompt submission by the hook ([claude-adapter.md § Approval gating](claude-adapter.md#approval-gating)); the launch writes a per-session `gates.json` (skill → approval dependencies + task folder) so the hook stays fast and offline. Ordering dependencies (`requires: done`) don't block prompts; the TUI's `f` (run next stage) follows all dependencies and stops at stages awaiting approval.
- Artifact changes are detected by polling output files while a session is live (≈1 Hz, SHA-256 compare).
- On reject, Grimoire writes the note to `feedback.md` under "## Plan feedback" and offers to send "Revise the plan based on feedback.md" to the session.
- If the effective workflow changes mid-task (the `resolved_hash` differs), Grimoire shows the change and asks whether to adopt it. Existing stage states carry over by stage id.

## Engine API (application layer)

```go
type WorkflowService interface {
    ListEffective(envID string) ([]workflow.Summary, error)
    Resolve(envID, workflowID string) (workflow.Effective, error)        // merged + provenance + hash
    Explain(envID, workflowID string) (workflow.Explanation, error)      // for the Effective view
    NextStage(task task.Task) (workflow.Stage, workflow.Readiness, error)
    MarkInProgress(envID, key, stageID string) error
    OnArtifactChanged(envID, key, artifact string) error
    Approve(envID, key, stageID, by string) error
    Reject(envID, key, stageID, note string) error
    Skip(envID, key, stageID string) error
}
```

Keep `domain/workflow` pure: merging, validation, the state machine, and readiness live there as plain functions that can be tested without I/O.
