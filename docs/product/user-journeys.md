# User Journeys

## J1 — First run

1. The user runs `grimoire`. `~/.grimoire/` doesn't exist yet.
2. The onboarding screen checks for `git` and `claude` on `PATH` and shows their versions. If either is missing, it says how to fix that.
3. **Register an environment.** If the current directory is a git repo, Grimoire offers it. Otherwise the user enters a path. Grimoire then:
   - creates `<repo>/.grimoire/` with `project.yaml`, `memory/`, and `tasks/`,
   - adds `.grimoire/` to `.git/info/exclude`, after showing the change and asking for approval.
4. **Connect Jira (optional).** The user enters the site URL and email. Grimoire opens the Atlassian API-token page in the browser, and the user pastes the new token. Grimoire runs a connectivity test, then saves the token to `~/.grimoire/secrets.yaml` (0600). The user then chooses which Jira project keys map to this environment. See [integrations.md § Jira setup flow](../architecture/integrations.md#jira-setup-flow-guided).
5. The user lands on the main workspace.

## J2 — Ticket to session (primary)

1. `grimoire` opens. If the current directory is inside a registered repo or one of its worktrees, that environment is selected. Otherwise the last-used environment is.
2. The **Tickets** tab lists assigned Jira tickets for the environment's projects. The user can filter (`/`) and see status and priority at a glance.
3. The user selects `ESM-123`. A detail panel shows the description, status, priority, components, and URL.
4. The user presses `Enter` (Start work).
5. **Preflight.** Grimoire checks the following and shows the result as a checklist:
   - repo exists and is clean enough to create a worktree,
   - `claude` is available,
   - the effective workflow resolves and validates,
   - the skills plugin was generated,
   - required plugins (if the workflow declares any) are present,
   - no other live session exists for this task.
   Problems are listed together with the action that fixes each one. Any fix that needs approval asks for it.
   For a new task the checklist shows the default branch name. The user can press `b` to edit it before starting; the edited name is validated (git ref rules, and it must not already exist). Pressing `Enter` without editing keeps the default.
   When more than one workflow applies, the checklist shows it as `‹ workflow › 2/3` and `w` cycles through them; it says so when the workflow is locked because a stage already started. When a check failed, `r` runs the checks again. A key that does not apply right now (for example `n` before the task has a session) shows a one-line notice in the dialog instead of doing nothing.
6. **Create or resume the task.**
   - New task: Grimoire creates `tasks/ESM-123/` with `task.yaml` and `ticket.md`, a worktree and branch, and starts a session.
   - Existing task: Grimoire offers **Resume last session** (`claude --resume`), **New session** (fresh conversation with the same artifacts), or **Cancel**.
7. Claude Code starts in an embedded PTY in the main workspace. Its cwd is the worktree, and focus goes to the terminal (**Terminal mode**).
8. The user types `/grimoire:research`. Claude follows the stage instructions and writes `research.md` into the task folder. The **Activity** tab streams hook events, and the **Plan** tab shows the stage list with live state.
9. `/grimoire:plan` writes `plan.md`. The stage moves to `awaiting-approval`.
10. The user presses the prefix key, then uppercase `P` to open the Plan tab. They read the plan and press `a` to approve. Grimoire records the approval in `task.yaml`.
11. `/grimoire:implement-plan` runs. If the user calls it before approving, Grimoire blocks the prompt and explains why ([claude-adapter.md § Approval gating](../architecture/claude-adapter.md#approval-gating)).
12. `/grimoire:review` writes `review.md`. The **Changes** tab lists the files changed against the base branch as a tree; selecting one shows the whole file with the changes highlighted.

## J3 — Parallel tickets

1. While ESM-123 is working, the user leaves Terminal mode (prefix key, then `Esc`) and starts ESM-130. A second worktree and session are created.
2. The sidebar's Sessions list shows both, with activity indicators: ESM-123 `● working`, ESM-130 `○ idle`.
3. When ESM-123 needs a permission, its indicator turns `◆ needs attention`, the status bar shows a notice, and the header shows `◆ 1`. The count also covers tasks with open evidence requests.
   In NAV mode, `g` jumps to the next session or task that needs the user: the terminal for a session, the Plan tab for a task with evidence requests. Repeated presses cycle through all of them.
4. The user switches sessions using lowercase `w` in NAV mode or prefix + `n`/`p` in Terminal mode. The PTY in the background keeps running and its output keeps being emulated, so switching back shows the current screen.

## J4 — Quit and resume

1. The user presses `q`. If any sessions are live, Grimoire asks whether to terminate N running Claude sessions and notes that they can be resumed later.
2. On confirmation, Grimoire sends each PTY a graceful terminate (SIGHUP, then SIGTERM, then SIGKILL after a timeout) and marks each session `suspended`.
3. The next day the user runs `grimoire` and sees ESM-123 in Sessions as `suspended`. `Enter` runs `claude --resume <session-id>` in the same worktree.

## J5 — Finish a task

1. In the task view the user presses `d` (Mark done).
2. Grimoire shows the branch and whether it's pushed (and how many commits aren't on the base), the worktree's uncommitted changes, and whether a session is running (it is stopped first; it stays resumable). It offers to:
   - keep the worktree (`⏎`),
   - remove the worktree (`w`, only if there are no uncommitted changes, untracked files included; then `y` to confirm),
   - delete the branch (a separate `y` after the worktree is gone). If commits would be lost (not on the base and not pushed) the confirmation says how many.
3. The task becomes `done` (`✓` in the Tickets tab) and moves to the COMPLETED group, which starts collapsed (`→` expands it, `/` finds it). Its artifacts and activity log are kept. Selecting it again recreates the worktree.

## J6 — Customize a workflow for one repo

1. Workflows tab → `software-development` (global) → **Override for this repo**.
2. Grimoire scaffolds `<repo>/.grimoire/workflows/software-development/workflow.yaml` with `extends: global:software-development`.
3. The user edits it: for example, appending a "run `make lint`" step to `implementation`, or adding a `security-review` stage.
4. The **Effective workflow** view shows the merged result and where each piece came from (global or local), and previews the generated skill text.
5. The skills plugin is regenerated. A running session picks up the change on its next launch (see [Q-07](../open-questions.md)).

## J7 — Plugin recommendation

1. Plugins tab → **Analyze**. Grimoire inspects the repo (languages, frameworks, tooling) and lists recommended marketplace plugins, each with the reasons for it.
2. The user selects one and gets an inspection screen: origin, components, hooks, MCP servers, permissions, and scope.
3. The user approves. Grimoire installs it through the Claude Code CLI at the scope the user chose.
