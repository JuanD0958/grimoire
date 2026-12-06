# Grimoire workflows compared with SkillFramework, Spec Framework and Claude Code workflow plugins

- **Date:** 2026-12-06
- **Compared:** Grimoire built-in workflows (`assets/workflows`, `software-development` v2.0.0), SkillFramework, Spec Framework 2.3.0, Anthropic's `feature-dev` plugin, and `obra/superpowers`. `code-review`, `pr-review-toolkit`, `ralph-loop` and `hookify` are covered briefly.
- **Sources:** Grimoire source code. SkillFramework's `workflows/help.md`. Spec Framework README, CHANGELOG and Spec Framework.dev docs. The READMEs of `anthropics/claude-plugins-official` and `obra/superpowers`, plus superpowers SKILL.md files. For feature-dev and superpowers, only READMEs and some SKILL.md files were read, not all of the command, agent or hook code.

## TL;DR

**Grimoire works at a different layer from the others.** SkillFramework, Spec Framework, feature-dev and superpowers are *methodologies that run inside one agent conversation*. Grimoire is an *orchestrator around sessions*: tickets, worktrees, parallel sessions and approvals that code enforces, wrapped around a methodology. Its built-in workflows already borrow Spec Framework's spec format and the checkpoint discipline these tools share.

| | Grimoire | SkillFramework | Spec Framework | feature-dev | superpowers |
|---|---|---|---|---|---|
| **Unit of work** | Ticket (Jira/Linear) → task | Project → milestone → phase → plan | Change proposal | One feature, one conversation | One feature/branch |
| **Best at** | Team brownfield work driven by tickets, several tickets at once | Solo projects from idea to roadmap to execution | Specs that accumulate as the source of truth in brownfield repos | Fast guided feature work | Engineering discipline: TDD, subagents, review |
| **Persistent artifacts** | `.grimoire/tasks/<KEY>/*.md`, private (excluded from git) | `.planning/` committed by default (configurable) | `Spec Framework/specs` + `changes/`, committed | None (chat only) | `docs/superpowers/{specs,plans}` committed; `.superpowers/sdd/` ledger ignored by git |
| **State tracking** | `task.yaml` per-stage state machine, updated by Grimoire | `STATE.md`, `ROADMAP.md`, kept by the agent | `tasks.md` checkboxes ("no hidden state") | In-session todos | `progress.md` ledger |
| **Approval gates** | **Enforced by code**: a hook blocks `/grimoire:<stage>` until the dependency is approved; approvals record the artifact's SHA-256 and go **stale** if it changes | Prompt-level (interactive vs YOLO mode) | Prompt-level ("does not enforce action results as policy gates") | Prompt-level (4 waits) | Prompt-level; its subagent-driven mode deliberately does *not* pause between tasks |
| **Ticket tracker** | Native (Jira, Linear, GitHub PR threads) | None | None (user-written examples only) | None | None |
| **Isolation and parallel work** | Worktree per ticket; several live sessions in one TUI | Parallel subagents *within* a phase (waves) | None; multi-repo "stores" (beta) | Parallel subagents within the conversation | Worktrees; serial implementer subagents |
| **Managing context** | One long interactive session per task, plus files and `--resume` | Fresh subagent per plan; `/clear` between steps | Fresh chat recommended for apply | Subagents for exploration and review | Fresh subagent per task with two-stage review |
| **Verification** | Spec scenarios → pass/fail with evidence; separate review stage | Verifier agent + conversational UAT + milestone audit | `Spec Framework validate` (structure), `verify` (expanded profile) | 3 parallel reviewer agents | TDD red-green, per-task spec and quality review |
| **Data the agent can't reach** | **Evidence protocol** (`evidence.md`: exact read-only query, then the developer pastes the result) | Asks in chat | — | — | — |
| **Customization** | YAML/MD workflows; per-repo overrides with provenance; shared protocols | `config.json` toggles, model profiles | Profiles, config `rules`, lifecycle actions, custom schemas (experimental) | None | Write your own skills |
| **Agent portability** | Claude Code only (behind an adapter) | Claude Code | About 47 tools through `.agents/skills` | Claude Code | Several harnesses |

## Each one in brief

### SkillFramework
A hierarchical planning system for **solo agentic projects**. `new-project` runs deep questioning → optional research with 4 parallel agents → `REQUIREMENTS.md` with REQ IDs → `ROADMAP.md` of phases. Then `plan-phase` → `execute-phase` (plans grouped in waves, run in parallel by subagents, then a verifier) → `verify-work` (UAT) → `audit-milestone`. Its strengths are **managing context** (fresh subagents, a `/clear` between steps, `STATE.md` and `.continue-here` for handoffs), **model profiles** per role, and a **quick** path for small tasks. Its weak spots for our use case: no concept of a ticket, it's built for planning a whole project rather than one ticket, and its gates rely on the prompt.

### Spec Framework
**Spec-driven development for brownfield repos.** `Spec Framework/specs/` holds the agreed current behavior. Each change has a `proposal.md`, delta specs (`ADDED`/`MODIFIED`/`REMOVED`/`RENAMED` requirements with `SHALL` + `WHEN`/`THEN` scenarios), an optional `design.md`, and a `tasks.md`. **Archive merges the deltas into the main specs**, so the specs build up over time. A CLI validates structure (`validate --strict`). As of 2.x it is skills-only, works with about 47 tools, and offers custom schemas and lifecycle hooks. It has no ticket integration, no worktree support and no enforced gates.

### Claude Code plugins
- **feature-dev** (Anthropic): 7 phases: discovery → parallel `code-explorer`s → clarifying questions → 2–3 `code-architect` options → implementation (after approval) → 3 parallel `code-reviewer`s → summary. Excellent, but it **keeps nothing on disk**, so a task can't survive across sessions.
- **superpowers**: brainstorming → design doc → worktree → plan → subagent-driven development (fresh implementer per task, spec-compliance and code-quality review after each) → TDD → code review → finish the branch. A SessionStart hook injects a bootstrap that makes the skills *mandatory*. It has the strongest engineering discipline of the group, and its artifacts are committed.
- **code-review**: 4 parallel reviewers with confidence scores from 0 to 100. Only findings scored 80 or higher are reported, which cuts noise.
- **pr-review-toolkit**: 6 specialized reviewer agents (silent failures, type design, tests, …).
- **ralph-loop**: a Stop hook that blocks exit and feeds the prompt back in until a completion promise is met. This is *autonomous* looping, the opposite of Grimoire's checkpoint philosophy.
- **hookify**: user-defined hook rules that warn or block. A generic deterministic gate mechanism, similar in spirit to Grimoire's approval hook.

## Where Grimoire is ahead

1. **Ticket-native.** Context comes from Jira/Linear, with the `ticket-context` protocol covering linked issues, linked Confluence pages, and ticket text treated as untrusted data. No other tool here knows what a ticket is.
2. **Enforced gates, not hoped-for gates.** The `UserPromptSubmit` hook exits 2 to block an unapproved stage (`cmd/grimoire/main.go`). Approvals pin the artifact hash and go stale when it changes (`domain/workflow/state.go`). Every other tool relies on the model obeying the prompt.
3. **Parallel tickets with real isolation.** A worktree per ticket and several embedded sessions. SkillFramework's parallelism is subagents inside one task. Spec Framework has none.
4. **Evidence protocol.** It formalizes "the agent can't reach prod, so ask for exactly one read-only query". This fits real team brownfield work, and no other tool here has it.
5. **Separate RCA workflow** (`bug-fix`: a reproduction, a hypothesis table, a mandatory checkpoint, and approval only once evidence confirms the root cause). SkillFramework's `/SkillFramework:debug` and superpowers' systematic-debugging are similar in spirit but have no gate.
6. **Per-repo overrides with provenance**, plus private artifacts that don't pollute the team's repo.

## Where Grimoire is behind (gaps)

| # | Gap | Who does it better | Severity |
|---|---|---|---|
| G1 | **Spec knowledge evaporates.** `spec.md` is per task and never merged into a living spec, so the next ticket on the same area starts from zero. | Spec Framework (archive merges deltas into `specs/`) | High |
| G2 | **Long single-session implementation.** Large plans run in one conversation, so context fills up and quality drops late in implementation. | SkillFramework and superpowers (fresh subagent per task/plan) | High for big tickets |
| G3 | **No structural validation before approval.** The hash gate checks *that* something was approved, not that `spec.md` has well-formed requirements and scenarios or that every plan task names the scenarios it verifies. | Spec Framework `validate --strict` | Medium |
| G4 | **Noisy single-pass review.** One reviewer, no confidence filter. | code-review (parallel reviewers, score ≥ 80), feature-dev, pr-review-toolkit | Medium |
| G5 | **No fast path for tiny tickets.** Seven stages and two approvals for a one-line change. (`ticket-triage` exists but is a different thing.) | SkillFramework `/SkillFramework:quick` | Medium |
| G6 | **Tests-first is not explicit** in `software-development`. `bug-fix` has a regression test; feature implementation doesn't enforce red→green. | superpowers TDD, SkillFramework `tdd.md` | Low–Medium |
| G7 | **Locked to Claude Code**, by design for the MVP. | Spec Framework (about 47 tools) | Low (planned via adapter) |
| G8 | **Nothing shared with the team.** Artifacts are private, so reviewers on the PR never see the spec or plan. | Spec Framework and superpowers commit their artifacts | Low–Medium (see Q-14) |

## Interop and conflict risks

- **superpowers inside a Grimoire session will fight the workflow.** Its SessionStart bootstrap makes its own skills mandatory (brainstorm first, its own plan format, no pausing between tasks). Grimoire's protocols say "stay in this stage, stop at checkpoints". Plugin Intelligence should **detect methodology plugins** (superpowers, SkillFramework, Spec Framework skills) and warn, or offer to disable them for Grimoire sessions.
- **Repos that already use Spec Framework**: Grimoire's `spec` stage should write or update `Spec Framework/changes/<KEY>/` instead of a private `spec.md`, so the team's specs stay authoritative.
- **SkillFramework `.planning/`** in a repo: no conflict (it's a different scope), but the context stage could read `.planning/codebase/*.md` as repository memory.
- **ralph-loop** is incompatible with checkpoints. Don't recommend it for Grimoire environments.

## Recommendations (ordered)

1. **G1 – Living specs (the biggest win).** Add an optional final `archive` stage, or an action in "finish task", that merges the task's approved requirements into `.grimoire/specs/<capability>.md` using Spec Framework's delta semantics, and lets the `context`/`spec` stages read those specs. If the repo has `Spec Framework/`, target it instead (opt-in, since it writes to a committed folder). *Needs an ADR: it changes the "artifacts are per task" model.*
2. **G3 – Deterministic artifact lint before approval.** A pure-Go checker in `domain/workflow` checks that `spec.md` requirements have scenarios with WHEN/THEN and stable IDs, and that every `plan.md` task has `verifies:` IDs covering every scenario. Run it when the user presses `a`, and block approval on errors. This is cheap and extends the advantage Grimoire already has in code-enforced gates.
3. **G2 – Optional subagent execution in `implementation`.** For plans with more than N tasks, the instructions offer to run each task in a fresh subagent with a short spec and quality review (the superpowers approach). Tick plan.md after each task, and keep the *deviation* checkpoint mandatory. Configure it via a stage parameter (`execution: inline | per-task-subagent`).
4. **G4 – Parallel, scored review.** The `review` stage dispatches 3–4 focused reviewers (spec compliance, bugs, security, conventions) and keeps only findings with confidence ≥ 80, each with `file:line`.
5. **G5 – `small-change` workflow:** context (with a checkpoint) → implementation → verification, with no spec. Triage could recommend it.
6. **G6 – Tests-first rule** in `software-development/implementation`: for each task, write or adjust the test first and confirm it fails for the right reason.
7. **Interop:** detect methodology plugins and Spec Framework/SkillFramework folders during preflight and Plugin Intelligence (see above).
8. **G8 (later):** optional "export to PR description" for spec and plan summaries, without committing `.grimoire/`.

What **not** to copy: SkillFramework's project-level roadmap planning (out of scope, since tickets come from the tracker), YOLO or auto modes, ralph-style autonomous loops, and superpowers' "don't pause between tasks". Each of these contradicts Grimoire's human-approval principle.
