# Custom and third-party skills in Grimoire sessions

- **Date:** 2026-12-06
- **Status:** Researched, **not scheduled**. Nothing here is a decision yet. If we build it, write an ADR and a roadmap milestone first.
- **Related:** [workflow-comparison.md](workflow-comparison.md), [claude-adapter.md](../architecture/claude-adapter.md), [plugin-intelligence.md](../architecture/plugin-intelligence.md), [Q-07](../open-questions.md)

## The question

Should Grimoire let users define their own skills, or add skills they find useful from elsewhere, and load them per workflow, repo or session?

## Requirements from the product owner

1. **Use case:** let users define their own skills, or install other skills they find useful.
2. **Never install skills into `.claude/`** (neither `<repo>/.claude/` nor `~/.claude/`). If someone wants that, they can ask Claude to do it. Grimoire won't, at least not now.
3. **Both workflow and user choose:** a workflow preloads some skills, and the user can add more when starting a session.

## What already exists

- Every session launches with `--plugin-dir <generated grimoire plugin>` (`internal/adapters/claude/launch.go`). That's how `/grimoire:*` stage skills reach Claude without touching the repo.
- M7 installs marketplace plugins through `claude plugin install --scope local|project|user` (Claude Code's own config, not per session).

So delivering extra skills per session costs little: the generator and the delivery path are already in place.

## Is it valuable?

### The argument against

The literal use case is already covered by Claude Code, without Grimoire:
- **Your own skills:** `~/.claude/skills/<name>/SKILL.md`. Grimoire sessions are normal Claude sessions, so they load these.
- **Useful skills from elsewhere:** plugins, which M7 already handles.

If that were the whole feature, we shouldn't build it. It would add a second place to define skills, which causes confusion, plus a new surface for untrusted content.

### Where the real value is

| Capability | Native Claude Code | Grimoire | Value |
|---|---|---|---|
| A workflow ships the skills it needs (e.g. bug-fix bundles an "RCA techniques" skill) | ✗ | ✓ | **High.** Workflows become self-contained, and stage instructions can rely on the skill being present. |
| A workflow preloads a set, and the user adds more at launch | ✗ (global or repo only) | ✓ | **Medium-high.** Keeps context clean, so Claude picks the right skill more reliably. |
| Resume reproduces the same skill set | ✗ | ✓ | Medium. Without it, resuming could quietly change Claude's behavior. |
| Private skills, not committed and not in `~/.claude` | ✗ | ✓ | Medium. Experimenting doesn't pollute your global setup. |
| Install from elsewhere (git, URLs) | Partly (plugins) | Possible | **Low at first.** Copying a folder into the library already counts as installing. |

**Conclusion:** the feature is not "skill management". It's that **workflows become bundles (stages + skills), and sessions get a curated, reproducible skill set.** That fits Grimoire's role as an orchestrator, and it's cheap.

## Proposed model

### Skill locations

```text
~/.grimoire/skills/<name>/SKILL.md            # personal library (global)
<repo>/.grimoire/skills/<name>/SKILL.md       # repo-private library (not committed; .grimoire/ is excluded)
<workflow>/skills/<name>/SKILL.md             # bundled with a workflow (global or repo workflow)
```

A skill folder may hold more than `SKILL.md` (reference files, scripts), the same as a Claude Code skill.

### Workflow preload

```yaml
# workflow.yaml
skills:
  preload: [rca-techniques, library:safe-migrations]   # bundled name, or library:<name>
```

- Repo overrides can add or remove preloaded skills, following the existing override and provenance rules ([workflow-engine.md](../architecture/workflow-engine.md)).
- Optionally, a stage can name the skills it relies on (`uses_skills: [...]`). The preflight check then warns if one is missing.

### Session selection

- When starting work, a picker shows the workflow's preloaded skills already checked, plus library skills unchecked. The user can add more.
- The chosen set is stored in the session YAML (`skills: [...]` plus a content hash for each), so `--resume` rebuilds the same set.
- Changes apply only at the next launch or resume, the same rule as stage skills ([Q-07](../open-questions.md)).
- The Context tab lists the loaded skills and where each one came from.

### Delivery

- Merge the selected skills into the **existing generated plugin** for the session and keep passing a single `--plugin-dir`. Nothing is ever written to `.claude/`.
- Consequence: skills appear as `/grimoire:<name>`. Generation must reject names that collide with stage skills (`plan`, `review`, …) or with each other.
- The generated plugin is currently per environment and workflow. A per-session skill set means the plugin directory becomes per session, or per unique skill set, e.g. `runtime/claude/<env>/<workflow>/<set-hash>/grimoire`.

### Installing from elsewhere (v1)

- "Install" means copying or `git clone`-ing a skill folder into a library. Grimoire doesn't download anything itself in v1.
- **The first time a new or changed library skill is loaded**, Grimoire shows an inspection screen: name, description, files, **bundled scripts flagged**, and the source if known. It needs approval. The approval is stored with the skill's content hash, so it has to be re-approved if the content changes, the same idea as stage approvals.
- No auto-updates.

## Risks

| Risk | Mitigation |
|---|---|
| Skills are untrusted instructions plus scripts Claude may run | First-load inspection with approval pinned to the content hash. Scripts are flagged. |
| Context bloat: every enabled skill's description sits in context | Preload per workflow instead of loading everything. Soft warning above about 10 skills. |
| A bundled skill contradicts Grimoire's stage protocols (e.g. "keep going without stopping") | Document the rule for workflow authors. Optionally lint bundled skills for known conflicting phrases. |
| Two places to define skills (`~/.claude/skills` and Grimoire libraries) | Document the difference clearly: Claude's are always on, Grimoire's are per workflow or session. |
| Scope creep toward a registry or marketplace (excluded by `idea.md`) | Grimoire only **selects and assembles** skills. It never hosts, publishes or auto-updates them. |

## Suggested order (if we build it)

1. Skills bundled with workflows, plus `preload` (most of the value).
2. Personal and repo libraries, plus the picker at session start, plus the skill set saved per session.
3. First-load inspection and approval for library skills.
4. *Later, only if people ask for it:* git sources managed by Grimoire with pinned commits.

**Test of value before starting:** would at least one built-in workflow (bug-fix, technical-investigation) clearly be better with a bundled skill, e.g. pulling the RCA or evidence-gathering guidance out of stage instructions into a reusable skill? If yes, step 1 pays off immediately.

## Open points

| # | Question | Leaning |
|---|---|---|
| S-1 | Namespace: `/grimoire:<name>` (single plugin, needs collision checks) or a separate prefix like `/my:<name>`? | `/grimoire:<name>`, unless a check shows a separate prefix is reliable (that needs Claude Code to accept a second `--plugin-dir`, which is unverified) |
| S-2 | Can an already installed marketplace plugin be turned on for one session only (e.g. `enabledPlugins` in the per-session `--settings`)? | Unverified. Needs a short spike against the current Claude Code version. |
| S-3 | Should Grimoire ever read team-shared skills from a committed folder of its own, or leave sharing to the repo's `.claude/skills/` (which Claude loads anyway)? | Leave it to `.claude/skills/` |
| S-4 | Plugin directory per session vs per skill-set hash | Per skill-set hash, so identical sessions reuse one directory |
