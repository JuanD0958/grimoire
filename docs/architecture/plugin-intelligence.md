# Plugin Intelligence (M7)

The goal is to understand the environment and recommend useful **existing** Claude Code plugins, then install the chosen ones only with explicit approval.

## Pipeline

```text
Discover marketplaces → Index plugins → Analyze repo + workflow needs → Match → Explain → Inspect → Approve → Install
```

### 1. Discover & index

- Read the user's configured Claude Code marketplaces and installed plugins. Use the CLI if it exposes them (`claude plugin marketplace list`, …). Otherwise read Claude Code's own config and cache files in **read-only** mode. The exact sources are verified at implementation time.
- Cache the index in `~/.grimoire/plugins/catalog.yaml`, with each entry's name, marketplace, version, description, and components (skills, commands, agents, hooks, MCP servers).
- **Never run plugin code during inspection.** Only parse manifests and files.

### 2. Project analysis (deterministic, no LLM in MVP)

Detectors scan the **main checkout** for marker files:

| Signal | Markers |
|---|---|
| Languages | `go.mod`, `package.json`, `pyproject.toml`, `Cargo.toml`, `pom.xml`, `*.csproj`, … |
| Frameworks | dependency names inside those manifests (react, next, django, spring, …) |
| Infra | `Dockerfile`, `docker-compose*`, `*.tf`, `k8s/`, `helm/`, `serverless.yml` |
| CI | `.github/workflows`, `.gitlab-ci.yml`, `.circleci` |
| Tools | linters and formatters config, test frameworks |

The output is a `ProjectProfile`, stored in `plugins/recommendations.yaml` per environment.

### 3. Workflow needs

Collected from the effective workflow's `requires_capabilities` (e.g. `jira-read`, `github-pr`, `browser-testing`) and from configured integrations.

### 4. Matching

Rule-based scoring:
- keyword and tag overlap between the profile/capabilities and the plugin's metadata
- a boost when a capability gap would otherwise exist
- a penalty if the plugin is already installed or overlaps one that is

Each recommendation lists **its reasons** ("Repo uses Terraform (12 *.tf files); plugin provides terraform skills + MCP server").

> LLM-assisted ranking (asking Claude headlessly) is a possible later enhancement. It's out of scope for the MVP.

### 5. Inspection screen (before any install)

Shows: origin (marketplace, source URL, git ref), version, components list, **hooks** (with their commands), **MCP servers** (with command/URL and env), declared permissions, dependencies, available install scopes, and a risk summary. Hooks, MCP servers, and network access are highlighted in `warn`.

### 6. Install

- Scope options: `user` (affects every repo, with an explicit warning), `project` (writes `<repo>/.claude/settings.json`, which is a **shared committed file**, so it needs a second confirmation), `local` (`.claude/settings.local.json`, per-user and gitignored). **Default: `local`.**
- Install runs through the Claude Code CLI in a visible PTY, so the user sees what happens.
- Worktree caveat: `local` scope settings live in the main checkout and **won't apply in worktrees** ([Q-06](../open-questions.md)). Resolve this before M7. One option is to pass the plugin through `--plugin-dir`/`--settings` per session instead of installing it into the repo.

## Explicitly excluded

Grimoire's own marketplace, a plugin SDK, building plugins, and auto-installing without approval.
