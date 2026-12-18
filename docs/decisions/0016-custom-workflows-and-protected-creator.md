# ADR-0016: Custom workflows and the protected workflow creator

- **Status:** Accepted (2026-12-17; confirmed by the developer in the GRIMOIRE-52 feedback stage, after #50, #51 and #52 were built on it)
- **Date:** 2026-12-16
- **Extends:** [ADR-0013](0013-spec-driven-hitl-workflows.md) (the built-in set and the update model, item 6) and [ADR-0014](0014-skills-plugin-per-workflow.md) (one skills plugin per workflow). No earlier decision is reversed (see "Relationship to earlier ADRs").

## Context
Many developers have their own way of working and find the built-in workflows too prescriptive. Today a user can copy a built-in folder and edit it by hand, but nothing explains that, nothing validates the result, and nothing protects the copy from the built-in update logic (`U` replaces a folder that differs from this release, ADR-0013 item 6).

Epic #47 adds **custom workflows** and a guided way to create them: a built-in workflow, `workflow-creator`, runs as a normal agent session, interviews the developer and drafts the stages. That introduces a new trust boundary: an agent session authors files that Grimoire then installs and later runs as instructions. CLAUDE.md requires a new ADR before diverging from a recorded decision, and the epic touches two of them. This ADR is the record the child issues build on (#50 marker and update protection, #52 protected loading, #55 local plugins, later).

## Decision
1. **Custom workflows live in `~/.grimoire/workflows/<id>/`, belong to one developer, and are never part of the binary.** They work under a Homebrew install because they are user data. A custom workflow carries a **`custom` marker**: a sidecar file next to `workflow.yaml` (not a field of it, because the draft controls `workflow.yaml`), written only by Grimoire's install step. The marker is `.custom.json` containing `{"custom": true}` (strict JSON, at most 1 KiB, validated by `schemas/custom.schema.json`; anything else means the folder is not custom). The marker, the version history and the change notes are excluded from the workflow hash. Scope is global for now (see "Deferred options"). Any new YAML or JSON file this requires ships with a JSON Schema.
2. **A built-in workflow `workflow-creator` creates and edits custom workflows, and it is protected:** no override, no copy, no user edit; only a release changes it. It is **loaded from embedded assets**, not seeded as an editable folder. Concretely:
   - it must not live in the tree that is seeded into the home (`assets/embed.go` embeds `all:workflows` and `builtinIDs()` lists every folder in it, so a creator folder there would be seeded and offered to `U`). Use a separate embed root or an explicit exclusion; #52 picks one;
   - a new source behind the `WorkflowSource` port provides it, and the skills generator receives its content rather than a path on disk;
   - resolution order is **protected, then repo, then global**. A repo or home folder with a protected id, or `extends: global:<protected id>`, is ignored or rejected with a notice. The protected ids are a domain constant, and the check lives in the app layer (`Resolve`, `ScaffoldOverride`, `Select`, listing);
   - "protected" covers the creator's definition, not its output; the output is guarded by decision 3. The creator's instructions ask for write access to the task folder only and no tracker or network use. Whether the runtime can enforce that is for #52 to determine; the install approval (decision 3) remains the real control.
3. **Draft-then-install.** The agent writes a **draft** into the task folder (and may run the linter on it). **Grimoire** validates it and installs it after the developer's approval, through its normal safe-write path, `fsstore.SafeJoin`. The agent never writes into `~/.grimoire/workflows/`. Draft content is untrusted, so:
   - the approval screen shows the full resolved content, the lint errors and warnings (warnings are acknowledged) and a content hash;
   - install works from a **snapshot** copied out of the live draft, and installs exactly the bytes that were hashed and approved. A change to the draft after approval invalidates the approval;
   - only Markdown and YAML files in the expected layout are accepted. Symlinks, `..` or absolute paths, dotfiles (including a forged marker or `.builtin.json`), `extends`, `overrides` and a `_protocols` folder inside the draft are rejected (listing the shared protocols by name in `workflow.yaml` stays allowed). The exact list is left to #50;
   - install is atomic (write to a temporary folder, then rename), so a crash never leaves a half-written workflow where a session could load it;
   - the linter warns on secret-like strings. Installed workflows are never uploaded or logged ([ADR-0012](0012-credentials-in-config-files.md)).
4. **Linter tiers:** **errors** (the workflow cannot load) and **warnings** (it runs but looks suspicious). Warnings never block an install; they are shown at approval time. The rules are pure functions in `domain/workflow`; the install orchestration lives in `app/workflows`, with file I/O behind a new port.
5. **Versioning.** Every install bumps `workflow_version`, a monotonic number set by the install step and never trusted from the draft; it identifies a local lineage only. Grimoire keeps the last **5** previous versions, each with an optional one-line change note. **Restoring is a new install of old content**; history is never rewritten. When the limit drops the oldest version, the developer sees a message. Tasks follow the current files through the existing "workflow changed, adopt" flow:
   - `workflow_version` is part of the workflow hash (as today), so each install and each restore makes tasks show "adopt". An install whose content is identical to the installed one is a no-op and bumps nothing;
   - adopt stays per task and is never forced; stage state carries over by stage id, so an install that removes or renames a stage loses that stage's state;
   - restore is invoked from the Workflows tab; where the history is stored is left to the install issue.
6. **Id collisions.** Creation refuses the ids of the current built-ins and of the protected workflows. A custom workflow is **never replaced by built-in updates**: `U`, seeding and the status check skip every folder that carries the marker, even if a later release ships the same id. The custom workflow keeps the id and keeps running, and a notice stays visible until the developer resolves it by **renaming** (new id, history carried over, marker re-written by install). Ids are lowercase kebab-case and may not start with `_`.
7. **Direction only (documented, not built).** Skills are already covered by GitHub issues #9 (workflow-bundled skills), #14 (personal and repo libraries with a picker) and #15 (inspect and approve), with spike S-1 for naming. The part not covered anywhere, **local plugins added by path** (recorded in Grimoire's own config with a content hash, never in the repo's `.claude/`), is tracked in #55. (Issue numbers in this ADR are GitHub issues, not rows of `docs/backlog/improvements.md`.) A possible later addition to #14: skills authored through the creator's draft-and-install flow.

### Lifecycle and scope
- **Delete** moves the folder to `~/.grimoire/workflows/.backup/` and is refused or warned about while an unfinished task uses the workflow. The generated plugin for it (ADR-0014) is regenerated from installed files and is never written by a draft.
- **Sharing.** The supported way to share a workflow today is a **repo override** (`<repo>/.grimoire/workflows/<id>/`). The marker, the history and the protection do not travel with a copied folder; a hand-copied folder has no valid marker and is not treated as installed. An import would go through the same lint and approval, and install would write a new marker.
- **Repo override of a custom id.** On a machine that lacks that custom workflow the override cannot resolve; the linter flags overrides that target a missing id.
- **Creator wording.** Go-side strings (lint messages, notices, TUI text) take runtime-specific wording from the adapter (archtest rule 6); the creator's instructions are asset Markdown.

### Deferred options
Not decided here and not built; each can be added without changing the decisions above.
- Repo-scoped custom workflows, created by the same draft-and-install flow.
- An unpruned install record (who, when, hash) and the workflow hash recorded in task state: [#56](https://github.com/JuanD0958/grimoire/issues/56).
- Export and import of a single workflow.
- A "pin this task to its current version" option.

## Alternatives considered
- **A workflow wizard in the TUI.** Rejected: it would duplicate in Go what the creator session does conversationally, it needs a form for every stage field, and any new workflow feature would need new UI. The creator is a workflow, so it improves with releases and costs no TUI code.
- **Git history in the home folder** (versions as commits). Rejected: it nests a git repository inside `~/.grimoire`, ties restore to the `git` binary and the user's git configuration, and keeps everything by default while we want a short fixed history (5 versions). That is more machinery than a rollback aid needs; a small fixed history in plain files is enough.
- **Seeding the creator as an editable folder** like other built-ins. Rejected: users could change or shadow the creator, which is the component that authors every other workflow, and `U` would then back up and replace their edits. Embedding it keeps "only a release changes it" true.

## Relationship to earlier ADRs
- **ADR-0013** (built-in set and update model, item 6): the set gains one protected built-in, `workflow-creator`, which is not seeded. The update logic (`.builtin.json`, `U`, `A`) is unchanged for built-ins; it additionally skips folders that carry the custom marker. Tasks follow a custom workflow through the same "adopt" flow.
- **ADR-0014** (plugin per workflow): a custom workflow gets its own `~/.grimoire/runtime/claude/<env>/<workflow-id>/grimoire` plugin like any other, and the creator uses the same layout. Nothing in it changes.

## Consequences
- Unblocks #50 (marker and built-in update protection), #52 (protected loading and override block) and #55 (later, local plugins).
- No implementation is part of this decision; the linter, install action, creator workflow and TUI entry point are other child issues.
- The creator's output is as trusted as the developer's review of it. Approval bound to a hash and install from a snapshot are the controls; Grimoire cannot judge instruction content.
- Custom workflows exist on one machine only: a machine switch or a disk failure loses them unless the home folder is backed up. They are plain files, safe to copy.
- `workflow_version` is local. The same id and version on two machines can differ in content; the hash is the identity.
- Because the version is in the hash, an install or a restore prompts adopt on every task that uses the workflow.
- Settled by the creator content (#53, 2026-12-17): the creator's stages and the three files it relies on (`workflow-request.md`, `reference/`, `draft/`) are described in `docs/architecture/workflow-engine.md`. No decision above changes.
- Adding a protected workflow needs a separate embed root or exclusion, a new `WorkflowSource` method and changes to `Resolve` and `ScaffoldOverride`; that work belongs to #52.

## Settled by the install issue (#51)
- **History storage:** `~/.grimoire/workflows/.history/<id>/<version>/` holds each replaced version's folder (without the marker) and `.history/<id>/index.yaml` (schema `schemas/history-index.schema.json`) lists the installed version first, then up to 5 previous ones, each with `version`, `date` (UTC), content `hash` and `note`. Versions that are not plain semver are stored as `legacy-<8 hex of the content hash>`.
- **Version storage:** `workflow_version` stays a string. Install sets it: `1.0.0` for a new workflow, otherwise the highest valid semver among the installed version and the history plus one patch. The draft's value is never used. The content hash that approval and history use leaves out the `workflow_version` line.
- **Accepted draft files:** `workflow.yaml`, `stages/<id>/stage.yaml` and `stages/<id>/*.md`, as regular files with `.md`, `.yaml` or `.yml` extensions. Rejected: symlinks, hidden files and folders, `extends`, `overrides`, `_protocols/`, `skills/` and anything else.
- **Size limits:** 256 KiB per file, 2 MiB and 200 files per draft; a change note is one line of at most 200 characters.
- **Concurrent installs:** the single-instance lock covers other processes; the service runs one install at a time (Q-20 in `docs/open-questions.md`).
- **Folders without a marker** are never overwritten by install or restore.

## Settled by the protected-loading issue (#52)
- **Embed root:** a separate root, `assets/protected/` (`<id>/` and `_protocols/`), not a folder of `assets/workflows/`. No seeding or built-in code path can reach it.
- **Runtime copy:** `~/.grimoire/runtime/protected/` is brought in line with the embed at every start by `Home.SyncProtected`, called after the single-instance lock is acquired (`Init` does not call it, so a second launch that the lock refuses cannot touch the running instance's copy). A copy that already matches is left untouched; otherwise it is rebuilt in a scratch folder and renamed into place. A write failure doesn't stop start; loading the creator then returns the error and never reads an older copy.
- **Source:** the existing `ListGlobalWorkflows` and `LoadGlobalWorkflow` return it with the source value `protected`; one new port method, `ShadowedProtected`, reports home or repo folders that carry a protected id.
- **Protocols:** it uses its own copies of the shared protocols, shipped in the protected root, so edits to `~/.grimoire/workflows/_protocols` can't change its instructions.
- **Refusals:** the adapter (`ScaffoldOverride`, `LoadLocalWorkflow`, `UpdateBuiltin`) and the service (`Resolve`, `ScaffoldOverride`, `extends: global:<protected id>`) each refuse with `workflow.ErrProtected`.
- **Workflows tab:** it is listed as "built-in · protected", read-only (`o` is disabled), and selectable for a task like any workflow.

## Not decided here
How delete and rename are built (a later issue), whether the marker shows in the Effective view, and the provenance label in the Workflows tab for built-in, custom and repo override (the protected label is settled above).
