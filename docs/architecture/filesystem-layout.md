# Filesystem Layout & Schemas

The filesystem is the only persistent store ([ADR-0003](../decisions/0003-filesystem-only-persistence.md)). Every YAML file has a JSON Schema in `/schemas` and a `version:` field so it can be migrated later.

## Global: `~/.grimoire/`

```text
~/.grimoire/
├── config/
│   ├── settings.yaml          # app settings (theme, prefix key, worktree root, …)
│   ├── repositories.yaml      # environment registry
│   └── integrations.yaml      # integration endpoints + secret *references*
├── secrets.yaml               # API tokens (mode 0600; kept out of config/ on purpose, ADR-0012)
├── workflows/                 # global workflows (seeded from built-ins; each has .builtin.json)
│   ├── _protocols/            # shared protocols appended to every skill (ticket-context, checkpoints, evidence)
│   ├── software-development/  # Feature (spec-driven)
│   ├── bug-fix/               # Bug Fix (root cause first)
│   ├── technical-investigation/
│   ├── small-change/          # tiny tickets: context → implement → verify, no approvals
│   ├── ticket-triage/         # ticket triage / Definition-of-Ready gate
│   └── .backup/               # previous copies replaced by "U update built-in"
├── plugins/
│   ├── catalog.yaml           # cached marketplace index (regenerable)
│   └── recommendations.yaml   # last analysis results per environment (regenerable)
├── knowledge/                 # global Markdown knowledge offered to all envs
├── worktrees/
│   └── <env-id>/<TICKET-KEY>/ # git worktrees, one per task
├── runtime/                   # regenerable runtime state; safe to delete when Grimoire is closed
│   ├── claude/
│   │   └── <env-id>/<workflow-id>/grimoire/ # generated Claude Code plugin (skills), per env and workflow (ADR-0014)
│   └── sessions/<session-id>/
│       ├── settings.json      # hooks-only settings passed via --settings
│       ├── system-prompt.md   # task context appended via --append-system-prompt
│       ├── gates.json         # skill → approval gates read by the hook bridge
│       ├── launch.json        # argv, cwd and GRIMOIRE_* env of the launch (Context tab)
│       └── events.jsonl       # hook events (append-only)
├── cache/                     # ticket cache, etc.
└── logs/grimoire.log
```

## Repository: `<repo>/.grimoire/` (main checkout only)

```text
<repo>/.grimoire/
├── project.yaml
├── workflows/                 # local workflows and overrides
│   └── software-development/workflow.yaml   # extends: global:software-development
├── specs/                     # living specs (ADR-0015): one file per capability, private
│   ├── index.md               # one line per capability: summary, last task, date
│   └── export-csv.md          # <capability>.md: requirements by name, scenarios, provenance, change log
├── memory/
│   ├── wiki-index.md          # cached summaries of high-value wiki pages (ticket-triage)
│   ├── architecture.md
│   ├── conventions.md
│   └── decisions.md
└── tasks/
    └── ESM-123/
        ├── task.yaml          # task + workflow state (Grimoire-owned)
        ├── ticket.md          # snapshot of the ticket at start (refreshable)
        ├── context.md         # stage artifacts (written by Claude via skills)
        ├── spec.md            # feature track
        ├── rca.md             # bug track
        ├── findings.md        # investigation track
        ├── evidence.md        # evidence requests E1… (open/answered/dropped) and results
        ├── plan.md
        ├── implementation.md
        ├── specs-baseline/    # copies of the capability files the spec stage read (concurrent-change check)
        ├── archive.md         # the proposed merge and its result (optional archive stage)
        ├── verification.md
        ├── review.md
        ├── feedback.md
        ├── activity.jsonl     # Grimoire actions: task/session/stage/approval/finish (Activity tab)
        └── sessions/
            └── 6f1c…e2.yaml   # one file per session
```

- `specs/` is created by Grimoire (empty) when a session launches for a task whose workflow has an `archive` stage; everything inside it is written by the `archive` stage after the developer approves the merge. `specs.external_dir` must be a relative path inside the repo and not under `.grimoire/`; an invalid value is ignored and explained in the task context.
- `.grimoire/` is added to `.git/info/exclude` (shared by all worktrees, since `info/exclude` lives in the common git dir), after approval. Grimoire never touches `.gitignore`.
- Worktrees **do not** contain `.grimoire/`. Claude reaches the task folder through `--add-dir` and absolute paths ([claude-adapter.md](claude-adapter.md)).

## Schemas (by example)

### `settings.yaml`

```yaml
version: 1
ui:
  theme: dark            # dark | light | auto
  prefix_key: "ctrl+]"
  fps: 30
  mouse: true           # forward the wheel to sessions (false = never capture the mouse)
sessions:
  worktree_root: ~/.grimoire/worktrees
  terminate_timeout: 5s
  scrollback_lines: 5000
runtime:
  default: claude
  claude:
    binary: claude       # or absolute path
    extra_args: []       # appended to every launch (e.g. ["--model", "opus"])
```

### `repositories.yaml`

```yaml
version: 1
environments:
  - id: esm-api
    path: /Users/juan/code/esm-api
    registered_at: 2026-12-04T10:00:00Z
last_used: esm-api
```

### `integrations.yaml`

```yaml
version: 1
jira:
  - id: work
    site: https://acme.atlassian.net
    email: juan@acme.com
    token_ref: secrets:jira/work     # resolved from ~/.grimoire/secrets.yaml (or env:VAR_NAME)
linear: []
github:
  - id: github                       # no token: Grimoire uses the logged-in gh CLI
```

### `secrets.yaml`

```yaml
version: 1                  # file mode must be 0600; Grimoire refuses to read it otherwise
secrets:
  jira/work: "ATATT3xFfGF0…"
```

### `<repo>/.grimoire/project.yaml`

```yaml
version: 1
id: esm-api
name: ESM API
default_branch: main
default_workflow: software-development
tickets:
  source: jira:work                 # integration id
  projects: [ESM]                   # tickets from these projects map to this env
  jql_extra: 'component = "api"'    # optional extra filter
worktrees:
  branch_prefix: { feature: feat/, bug: fix/, default: task/ }
  base: origin/main                 # base ref for new branches
setup:                              # optional commands run in a new worktree (after approval, once)
  - npm ci
research_sources: [esm-web, esm-infra]   # other env ids readable for cross-repo research
specs:                              # optional (ADR-0015)
  external_dir: docs/specs          # committed folder in the repo, offered as a second archive target
```

### `task.yaml`

```yaml
version: 1
key: ESM-123
source: jira:work
title: Add retry policy to outbound webhooks
status: active                       # new | active | paused | done | abandoned
created_at: 2026-12-04T10:05:00Z
worktree:
  path: /Users/juan/.grimoire/worktrees/esm-api/ESM-123
  branch: feat/esm-123-add-retry-policy
  base: origin/main
workflow:
  id: software-development
  resolved_hash: sha256:9a1f…        # hash of the effective workflow at task start
  stages:
    validation:     { state: done }
    research:       { state: done }
    planning:
      state: approved
      approval: { by: juan, at: 2026-12-04T11:20:00Z, artifact_sha256: "c0ffee…" }
    implementation: { state: in-progress }
    verification:   { state: pending }
    review:         { state: pending }
    feedback:       { state: pending }
last_session: 6f1c…e2
```

### `sessions/<id>.yaml`

```yaml
version: 1
id: 6f1c4b2a-…-e2           # == Claude Code --session-id
task: ESM-123
runtime: claude
runtime_version: 2.x.y
cwd: /Users/juan/.grimoire/worktrees/esm-api/ESM-123
started_at: 2026-12-04T10:06:00Z
last_activity_at: 2026-12-04T12:41:13Z
ended_at: null
process_state: running        # starting | running | exited | crashed | suspended
exit_code: null
resumed_from: null            # previous session id if this is a fork
```

## Write rules

- **Atomic writes:** write to a temp file in the same directory, `fsync`, then `rename`.
- **Ownership:** Grimoire owns `task.yaml` and `sessions/*.yaml`. Claude (through skills) owns the stage artifacts `*.md`. Grimoire only **reads** artifacts and hashes them for approvals.
- **Path validation:** every write path is cleaned and checked to be inside an allowed root (`~/.grimoire` or `<repo>/.grimoire`). Ticket keys are validated against `^[A-Z][A-Z0-9_]*-\d+$` (Jira) or the tracker's equivalent before they're used in paths.
- **Concurrency:** one Grimoire process per machine, enforced by a lock file at `~/.grimoire/runtime/grimoire.lock` holding the PID. A second instance exits with a message naming the PID holding the lock ([Q-05](../open-questions.md)). A stale lock (dead PID) is taken over.
