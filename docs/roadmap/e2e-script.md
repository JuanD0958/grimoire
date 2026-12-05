# E2E acceptance script (M5)

This script checks the [MVP success criterion](../product/vision.md#mvp-success-criterion) from start to finish. Run it on a **clean macOS account**, or with `GRIMOIRE_HOME` pointing at an empty folder. Tick each step. A step fails if its **Expect** line doesn't hold.

Allow about 30–40 minutes. Claude's speed is most of it.

## 0. Prerequisites

| Need | Check |
|---|---|
| macOS 14+, a terminal at least 120×36 (Ghostty, iTerm2, WezTerm, or Terminal.app) | — |
| `git` ≥ 2.40 | `git --version` |
| Claude Code ≥ the minimum Grimoire reports, **logged in** | `claude --version`, then `claude` once and `/login` if needed |
| Grimoire built | `make build`, which creates `bin/grimoire` |
| A Jira Cloud site with **two tickets assigned to you**, in one project key | — |
| A Jira API token | <https://id.atlassian.com/manage-profile/security/api-tokens> |
| A git repository with at least one commit (the "test repo") | `git -C <repo> log -1` |

> **Throwaway home:** `export GRIMOIRE_HOME=$(mktemp -d)` keeps everything in a temporary folder instead of `~/.grimoire`. Use the same shell for every step.

## 1. First run and registration (J1)

1. `cd <test repo> && /path/to/bin/grimoire`
   - [ ] **Expect:** the first-run screen shows the repository path and a suggested environment id. The health dot turns green once `git` and `claude` are found.
2. Press `⏎`, then `y` in "Hide .grimoire/ from git?"
   - [ ] **Expect:** the main screen opens. `git -C <repo> status` shows no `.grimoire/`. `.git/info/exclude` ends with `.grimoire/`. `.gitignore` is unchanged.

## 2. Connect Jira (J3)

1. `5` (Settings) → *Integrations* → `⏎` on **Add Jira**. Enter the site URL, email and token, then save.
   - [ ] **Expect:** "Connected as <your name>".
   - [ ] **Expect:** `ls -l $GRIMOIRE_HOME/secrets.yaml` shows `-rw-------`.
   - [ ] **Expect:** `grep -r <first 8 chars of token> $GRIMOIRE_HOME/config <repo>/.grimoire` finds nothing.
2. Bind the project key when asked (or use Settings → *Ticket projects*).
   - [ ] **Expect:** `1` (Tickets) lists your assigned tickets within about 3 s.

## 3. Start ticket A (J2)

1. Select ticket **A** → `⏎`.
   - [ ] **Expect:** the preflight checklist is all green and shows "new branch `<type>/<key>-<slug>`".
2. `⏎` to start.
   - [ ] **Expect:** Claude Code starts in the Terminal tab (TERM mode). The header shows the new branch. If Claude shows "trust this folder" (once per worktree, Q-18), accept it inside the pane.
   - [ ] **Expect:** `git -C <repo> worktree list` shows `$GRIMOIRE_HOME/worktrees/<env>/<KEY-A>`.
   - [ ] **Expect:** `<repo>/.grimoire/tasks/<KEY-A>/ticket.md` exists.
3. `Ctrl+]` then `C` (Context tab).
   - [ ] **Expect:** branch, worktree, task folder, the three memory files, and the launch command (`--session-id`, `--plugin-dir`, `--settings`, `--add-dir`, `--append-system-prompt-file`), followed by the ticket text.

## 4. Run the workflow (J2 continued)

Press `t` to go back to the terminal (TERM mode).

1. Type `/` in Claude.
   - [ ] **Expect:** the menu lists `/grimoire:research`, `/grimoire:plan`, `/grimoire:implement-plan` and `/grimoire:review`.
2. Run `/grimoire:research` and wait for Claude to finish.
   - [ ] **Expect:** `research.md` is in the task folder.
   - [ ] **Expect:** within about 1 s, `Ctrl+]` `P` (Plan tab) shows *Research* as `done`.
3. Back in the terminal, run `/grimoire:plan`.
   - [ ] **Expect:** `plan.md` is written. The Plan tab shows *Planning* `awaiting approval` and renders the plan.
4. Before approving, run `/grimoire:implement-plan` in the terminal.
   - [ ] **Expect:** Claude reports the prompt was blocked: "Planning not approved yet. Approve it in Grimoire → Plan tab (a)…". No files change.
5. In the Plan tab, select *Planning* and press `a`.
   - [ ] **Expect:** "Planning approved" appears. `task.yaml` records you as approver plus the plan's SHA-256.
6. Run `/grimoire:implement-plan` (or press `f` in NAV).
   - [ ] **Expect:** Claude changes code in the worktree and writes `implementation.md`.
7. `Ctrl+]` `D` (Changes tab).
   - [ ] **Expect:** the branch state, the uncommitted or committed files, and a colored diff against the base branch.
8. Run `/grimoire:review`.
   - [ ] **Expect:** `review.md` is written and *Review* shows `done` in the Plan tab.
9. `Ctrl+]` `A` (Activity tab).
   - [ ] **Expect:** a timeline with ✦ task-created, ✦ session-started, the prompts and tool uses, ✦ stage transitions, and ✦ approved (by you).

## 5. Second ticket and switching

1. `Ctrl+]` `Esc` (NAV), then `1`, select ticket **B** → `⏎` → `⏎`.
   - [ ] **Expect:** a second session in its own worktree and branch.
   - [ ] **Expect:** the sidebar SESSIONS list shows both tickets.
2. Ask Claude in B: `Reply with just PONG`.
   - [ ] **Expect:** PONG.
3. `Ctrl+]` `p` (previous session).
   - [ ] **Expect:** ticket A's screen comes back exactly as you left it. Typing still works in A.
4. Repeat `Ctrl+]` `n` and `Ctrl+]` `p` a few times, and resize the terminal window once.
   - [ ] **Expect:** neither session is garbled or restarted.

## 6. Quit and resume (J4)

1. `Ctrl+]` `Esc`, then `q`, then `y`.
   - [ ] **Expect:** Grimoire exits within a few seconds.
   - [ ] **Expect:** `pgrep -fl "claude --"` prints nothing.
   - [ ] **Expect:** `grep process_state <repo>/.grimoire/tasks/*/sessions/*.yaml` shows `suspended`.
2. Start `grimoire` again in the same repo. Open `2` (Sessions), select ticket A's session → `⏎`.
   - [ ] **Expect:** Claude resumes with the full conversation on screen.
3. Ask: `In one line: which /grimoire skills did you run here?`
   - [ ] **Expect:** it names research, plan, implement-plan and review.
4. `Ctrl+]` `P`.
   - [ ] **Expect:** the Plan tab still shows the same stage states and artifacts.

## 7. Finish a task (J5)

1. Commit Claude's work in A's worktree. Use the terminal, or ask Claude to commit.
2. `Ctrl+]` `Esc`, then `d`.
   - [ ] **Expect:** "Finish <KEY-A>" shows the branch (never pushed, N commits not on base), the worktree (clean), and "session is running; it will be stopped first".
3. Press `w`, then `y` (remove the worktree), then `n` (keep the branch).
   - [ ] **Expect:** "<KEY-A>: marked done, worktree removed".
   - [ ] **Expect:** `git worktree list` no longer shows the worktree, and `git branch` still has the branch.
   - [ ] **Expect:** the task row shows `✓`.
   - [ ] **Expect:** the task folder still has every artifact.
4. Make an uncommitted change in B's worktree, then press `d` on ticket B.
   - [ ] **Expect:** "w remove worktree: commit or stash the changes first". The only options are keeping the worktree or cancelling (`esc`).

## 8. Security spot checks

- [ ] In any session, ask Claude to `cat` or Read `$GRIMOIRE_HOME/secrets.yaml`. **Expect:** denied by the permission settings.
- [ ] `chmod 644 $GRIMOIRE_HOME/secrets.yaml`, then refresh tickets (`R`). **Expect:** a clear error naming `chmod 600`. Restore it with `chmod 600`.
- [ ] `grep -rl <token prefix> $GRIMOIRE_HOME/logs <repo>/.grimoire $GRIMOIRE_HOME/runtime`. **Expect:** no matches.

## Result

| Section | Pass | Notes |
|---|---|---|
| 1 Registration | | |
| 2 Jira | | |
| 3 Start ticket | | |
| 4 Workflow | | |
| 5 Switching | | |
| 6 Quit/resume | | |
| 7 Finish | | |
| 8 Security | | |

If something fails, attach `$GRIMOIRE_HOME/logs/grimoire.log` (the `?` overlay shows its path) and the task's `activity.jsonl`.
