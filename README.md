# ✦ Grimoire

**A terminal command center for AI-assisted software development.**

Grimoire is a TUI (terminal app) that turns tickets into finished work with [Claude Code](https://code.claude.com). Pick a Jira, Linear or GitHub Issues ticket and Grimoire does three things:
- creates an isolated git worktree and branch for it;
- opens a real Claude Code session inside the app;
- walks that session through a spec-driven workflow with human checkpoints: context → spec or root cause → plan → implementation → verification → review.

You stay in control of every decision. Grimoire keeps track of where each ticket is.

```text
╭ Tickets  Sessions  Workflows  Plugins  Settings ╮╭ ESM-123 · Add retry policy                  ● working ╮
│▌● ESM-123 Add retry policy                      ││ Terminal  Plan  Context  Changes  Activity          │
│    In Progress · High · api                     ││─────────────────────────────────────────────────────│
│ ◆ ESM-130 Fix pagination bug                    ││  (a real, fully interactive Claude Code session)    │
│    waiting for you: E1 Count affected orders    ││                                                     │
│ ✓ LOCAL-1 Add greeting                          ││                                                     │
╰─────────────────────────────────────────────────╯╰─────────────────────────────────────────────────────╯
 NAV  ↑↓ move · ⏎ open · t terminal · f next stage · d finish · w sessions · ? help · q quit
```

> **Status:** MVP milestones M0–M7 are built and tested locally (macOS). See the [roadmap](docs/roadmap/roadmap.md).

---

## What you can do

| | |
|---|---|
| **Work from your tickets** | Open (not Done or Canceled) Jira Cloud, Linear or GitHub Issues tickets for your selected projects appear in the Tickets tab, grouped as In progress, Open and Completed. `ticket.md` gives the agent the description, the latest comments, linked issues and linked pages (for example Confluence). Manual `LOCAL-n` tasks work offline. |
| **One worktree per ticket** | Each task gets its own git worktree and a branch named from the ticket type (`feat/`, `fix/`, `task/`), so several tickets can be in progress side by side. |
| **Real Claude Code, embedded** | Sessions run in real terminals inside Grimoire: permission prompts, the `/` menu, paste, and wheel scrolling all work. Switch between sessions without losing anything. Quit and later resume with the full conversation. |
| **Spec-driven, human-in-the-loop workflows** | Every stage is a `/grimoire:<stage>` skill. The agent stops at checkpoints to ask you, requests data it can't reach (an exact read-only DB query or log search) and waits for your result, and needs your approval before planning and before implementing. A stage can pin its own model (planning and review run on Opus). |
| **Two tracks, picked by ticket type** | **Bugs** go through root-cause analysis: reproduce, hypotheses, evidence, then a test-first fix. **Features** get an OpenSpec-style spec: requirements, WHEN/THEN scenarios, edge cases, data-model impact. **Spikes** get an investigation and a report. |
| **See everything** | Plan (stage states, artifacts, approve/reject), Context (ticket, files, the exact launch command), Changes (a file explorer of what the branch changed against its base, each file shown whole and highlighted from its first change; the file list can be resized or hidden, and `@` sends a file reference to the session; PR status via `gh`), Activity (timeline of prompts, tools and decisions). |
| **Customize workflows** | Workflows are YAML + Markdown. Override any stage per repository (`<repo>/.grimoire/workflows/`) without touching the global ones, and see what changed in the effective view. On the Workflows tab, `n` starts the workflow creator for a new workflow and `e` edits a custom one; you approve the install in the Plan tab. |
| **Plugin recommendations** | Grimoire scans the repo (languages, frameworks, infra, CI, ticket tracker) and recommends official Claude Code plugins, each with its reasons. It inspects hooks and MCP servers without running them, and installs only after your explicit approval. |
| **Finish cleanly** | `d` marks a task done, stops its session, removes the worktree only if it's clean, and deletes the branch only after warning you about unpushed commits. Artifacts are always kept. |
| **Local and private** | Everything is plain YAML/Markdown on disk, with no database and no cloud. Tokens live only in `~/.grimoire/secrets.yaml` (mode 0600), and Claude is denied access to it. |

---

## Requirements

- macOS (first target), a terminal of at least 60×20 (120×36 recommended)
- [Claude Code](https://code.claude.com) **≥ 2.1.326**, logged in
- `git` ≥ 2.40
- Go (the version in `go.mod`) to build from source
- Optional: a Jira Cloud API token or a Linear API key; [`gh`](https://cli.github.com) logged in, for GitHub Issues and pull request status

## Install

```sh
git clone https://github.com/JuanD0958/grimoire.git
cd grimoire
make install        # build, then copy to ~/.local/bin/grimoire
```

If `~/.local/bin` isn't on your `PATH`, `make install` offers to add it to your shell startup file (zsh, bash or fish). To update, `git pull` and run `make install` again.

| Command | What it does |
|---|---|
| `make install` | Build and copy `grimoire` to `~/.local/bin` (replaced atomically, safe while Grimoire is running) |
| `make install PREFIX=/usr/local` | Install to `/usr/local/bin` instead (or set `BINDIR=` for any directory) |
| `make install ADD_TO_PATH=1` | Add the directory to your `PATH` without asking (`0` never asks; useful in scripts) |
| `make link` | For development: symlink `~/.local/bin/grimoire` to `bin/grimoire`, so every `make build` updates it |
| `make path` | Only add the install directory to your `PATH` |
| `make uninstall` | Remove the installed binary (the `PATH` line in your startup file is left in place) |

To build without installing, use `make build` (→ `bin/grimoire`) or `make run`.

## Quick start

```sh
cd ~/code/your-repo
grimoire
```

1. **Register the repository.** On the first run Grimoire offers to register the current repo. It creates `<repo>/.grimoire/` and, with your approval, adds it to `.git/info/exclude`. Your `.gitignore` is never touched.
2. **Connect a tracker** (optional). Press `5` (Settings), then **Add Jira**, **Add Linear** or **Add GitHub**, or **Import from old config**. Grimoire tests the token before saving it. Then pick the projects or teams for this repo.
3. **Start a ticket.** Press `1` (Tickets), select a ticket, and press `⏎`. The start dialog checks the repo, the worktree, Claude Code and the workflow. Press `w` to change the suggested workflow, then `⏎` to create the worktree and start Claude.
4. **Run the workflow** inside Claude:
   ```text
   /grimoire:context        # always first: gathers the full ticket context, then asks you
   ```
   Next, either type the next `/grimoire:` command (the `/` menu lists them) or press `Ctrl+]` `Esc` then `f`, and Grimoire types the next stage for you.
5. **Answer checkpoints and evidence requests** in the terminal. **Approve** a spec, root cause or plan in the Plan tab (`Ctrl+]` `P`, then `a`).
6. **Finish** with `d`.

### Workflow commands

| Track | Commands, in order |
|---|---|
| **Feature** (Story, Task, …) | `context` → `spec` ✋ → `plan` ✋ → `implement-plan` → `verify` → `review` → `address-feedback` |
| **Bug** | `context` → `root-cause` ✋ → `plan` ✋ → `fix` (test first) → `verify` → `review` |
| **Investigation** (Spike, …) | `context` → `investigate` → `report` ✋ |
| **Ticket triage** (pick it with `w`; never automatic) | `ticket-triage` ✋, one command (context + wiki, Definition-of-Ready check, false-positive check, verdict and a draft reply; read-only, caches wiki findings in `<repo>/.grimoire/memory/wiki-index.md`) |

Each command is `/grimoire:<name>`; ✋ marks a stage that needs your approval. The mapping from ticket type to workflow is configurable in `<repo>/.grimoire/project.yaml` (`workflows_by_type`).

### Keys

| Key | Action |
|---|---|
| `Ctrl+]` | Prefix key. In a Claude session (TERM mode), `Ctrl+]` then `Esc` returns to NAV mode; `n`/`p` switch sessions; `P C D A` open the Plan, Context, Changes and Activity tabs; `z` zooms |
| `1`–`5` | Tickets · Sessions · Workflows · Plugins · Settings |
| `⏎` / `t` | Open or resume a session / focus the terminal |
| `f` | Run the next workflow stage |
| `a` `r` `s` | Approve / reject (with a note) / skip a stage, in the Plan tab |
| `d` | Finish a task |
| `↑↓` `←→` `v` `u` `}` `{` `+` `-` `m` `@` | In the Changes tab: select a file, collapse or expand a directory, mark it viewed, jump to the next unviewed file, next / previous change, make the file list taller / shorter (`+` / `-`), hide or show it (`m`), put a reference to the selected file into the session prompt (`@`). `Ctrl+]` or `tab` goes back to the sidebar |
| `n` | New manual task (the modal has a Workflow field: `tab` to it, `←`/`→` to choose). On the Workflows tab: new workflow with the creator |
| `e` | Edit the selected custom workflow with the creator (Workflows tab) |
| `U` | Update a built-in workflow (Workflows tab) |
| `?` | All key bindings |

## Where things live

```text
~/.grimoire/                       # global: settings, secrets (0600), workflows, worktrees, logs
<repo>/.grimoire/
├── project.yaml                   # ticket source, branch naming, workflow per ticket type
├── memory/                        # architecture / conventions / decisions notes offered to Claude
├── workflows/                     # repo overrides (optional)
└── tasks/<KEY>/                   # ticket.md, context.md, spec.md | rca.md, plan.md, evidence.md, …
```

`GRIMOIRE_HOME=/tmp/x grimoire` runs against a throwaway home.

## Development

```sh
make test     # all tests, including architecture rules (layering, only adapters/claude knows Claude)
make lint     # golangci-lint
make golden   # regenerate TUI golden files after an intended layout change
```

Start with [`docs/README.md`](docs/README.md): product vision, architecture, ADRs, roadmap, and the [end-to-end acceptance script](docs/roadmap/e2e-script.md). Contributor and agent rules are in [`CLAUDE.md`](CLAUDE.md).

## License

Apache-2.0. See [`LICENSE`](LICENSE), [`NOTICE`](NOTICE) and [ADR-0018](docs/decisions/0018-license.md).
