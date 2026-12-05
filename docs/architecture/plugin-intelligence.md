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

## As implemented (M7, 2026-12-04)

Verified against Claude Code 2.1.326.

- **Catalog = the official marketplace only** (user decision). `claude plugin marketplace list --json` gives its `installLocation`; Grimoire reads `<location>/.claude-plugin/marketplace.json` (317 plugins) read-only. Installed state comes from `claude plugin list --json` (local/project installs count only for this repo's path), install counts from `claude plugin list --available --json` (best effort, tie-break only). The ~3,840-entry community directory is not recommended. The last analysis per environment is cached in `~/.grimoire/plugins/recommendations.yaml` (regenerable).
- **Profile** (`domain/plugin.Detect`): bounded walk of the main checkout (skips `.git`, `node_modules`, `vendor`, `dist`, `build`, `target`, venvs, `.terraform`, …; ≤ 50,000 files); manifests up to 2 levels deep (monorepos); git remotes from `.git/config`. Signals: languages (marker + file counts; a lone `package.json` isn't JavaScript; TypeScript replaces JavaScript), frameworks/tools from dependencies (React, Next.js, Vue, Angular, Svelte, Playwright, Django, FastAPI, Flask, …), infra (Terraform, Docker, Kubernetes, Serverless), CI (GitHub Actions, GitLab CI), and integrations (GitHub remote; the environment's Jira/Linear ticket source). Workflow `requires_capabilities` is not used yet (the built-ins declare none).
- **Matching** (`domain/plugin.Match`): a signal tag equal to a part of the plugin name scores 10 when the rest of the name is generic (`lsp`, `mcp`, `cli`, …) and 5 otherwise (so `ui5-typescript-conversion` doesn't match every TypeScript repo); description words score 4 each (max 8 per signal). An installed plugin covering the same signal costs 6. Threshold 8; ties by install count. Every recommendation lists its reasons.
- **Inspection**: reads only JSON/Markdown files: inline components in `marketplace.json`, `.claude-plugin/plugin.json`, `hooks/hooks.json`, `.mcp.json`, `.lsp.json`, `skills/*/SKILL.md`, `commands/*.md`, `agents/*.md`. MCP servers show transport, target and referenced env vars (e.g. `${GITHUB_PERSONAL_ACCESS_TOKEN}` in headers); hooks show event, matcher and command. Remote-source plugins are marked incomplete ("files are fetched at install time"). A risk summary lists hooks, MCP servers (network/local program, env), and LSP binaries.
- **Install** needs: scope choice (local default; project → a second confirmation naming the shared file; user → warning) and a final screen showing the exact command and the file it changes, then `y`. Grimoire runs `claude plugin install <id> --scope <scope> --json` non-interactively in the main checkout (scrubbed env) and shows the CLI's output. *Deviation from "visible PTY": the command is shown before approval and its full output after; plugins that install by running a marketplace-declared command are refused (never auto-accepted).* Only official-marketplace ids can be installed.
- **Worktrees (Q-06):** sessions in a linked worktree load the main checkout's `.claude/settings.local.json`, and `claude plugin … --scope local` run inside a worktree writes the main checkout's file. So `local` installs apply to every Grimoire worktree of the repo. Verified: after a `local` install through Grimoire, `/plugin` → Installed in a worktree session listed it under *Local*. Note: starting a session in the worktree also adds a registry entry for the worktree path; uninstalling needs `--scope local` in both places.
