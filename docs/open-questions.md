# Open Questions

Don't silently resolve these. Answer each one here, and link an ADR if the answer is architectural.

| ID | Question | Needed by | Default / leaning | Status |
|---|---|---|---|---|
| Q-01 | Which Go VT emulator (`charmbracelet/x/vt` vs `hinshun/vt10x` vs fork)? | M0 | `x/vt` is deprecated → `charm.land/cvt` v1.0.0 + small patches (M0-report) | **Answered 2026-12-04 (M0):** `charm.land/cvt` with small patches |
| Q-02 | Default prefix key that doesn't collide with Claude Code or common terminals | M0 | `Ctrl+]` | **Answered 2026-12-04 (M0):** `Ctrl+]` |
| Q-03 | Forward mouse events to the PTY (Claude Code mouse support) or keep mouse for Grimoire UI? | M2 | Not forwarded in MVP | **Answered 2026-12-04:** not forwarded in the MVP. **Revised 2026-12-04 (M5):** the **wheel** is forwarded. Grimoire captures the mouse only while the visible session can use it: it enabled mouse reporting (Claude Code's full-screen UI scrolls itself), or it has main-screen scrollback, which Grimoire then shows itself. Clicks and drags aren't forwarded, so text selection uses ⌥-drag (iTerm2) or ⇧-drag (Ghostty, WezTerm, kitty). `ui.mouse: false` turns capture off |
| Q-04 | Allow >1 live session per task (e.g. a second "reviewer" session read-only)? | M2 | No, 1 per task | **Answered 2026-12-04:** one live session per task |
| Q-05 | Second Grimoire instance: exit, or read-only mode? | M1 | Exit with message | **Answered 2026-12-04:** exit with a message naming the lock-holder PID; take over stale locks |
| Q-06 | Untracked local files (`CLAUDE.local.md`, `.claude/settings.local.json`, `.env`) are missing in worktrees. Copy, symlink, or ignore? Affects `local`-scope plugin installs. | M2 / M7 | Offer opt-in `worktrees.copy: [...]` list in `project.yaml`, symlink by default for `CLAUDE.local.md` | **Answered 2026-12-04:** opt-in `worktrees.copy: []` in `project.yaml` (empty by default); listed files are copied into a new worktree once. No default symlink. Plugin `local` scope still open for M7 |
| Q-07 | Workflow/skill changes mid-session: tell the user to restart, or auto-resume (`--resume`) the session with the new plugin? | M4 | Show "skills changed, resume to apply" badge | **Adopted default 2026-12-04 (M4):** badge on the session; skills apply on the next launch/resume. No automatic restart |
| Q-08 | Must YAML round-trips keep user comments (users edit `project.yaml` by hand)? | M1 | Yes for user-edited files → use yaml.v3 Node API or `goccy/go-yaml` | **Answered 2026-12-04:** yes, preserve comments in user-edited files using the `yaml.v3` Node API |
| Q-09 | Can "read-only" cross-repo research be enforced (e.g. a `PreToolUse` hook denying Write/Edit outside cwd + task dir), or only instructed? | M8 | Enforce with PreToolUse hook | Open |
| Q-10 | How do generated skills reference the task folder: env var, absolute paths (per-task plugin), or system-prompt reference? | M0 | System-prompt reference, per-env plugin | **Answered 2026-12-04 (M0):** system-prompt reference + per-env plugin works (Spike B2) |
| Q-11 | Need Jira Server/Data Center (PAT auth) support? | M3 | Cloud only | **Answered 2026-12-04:** Jira Cloud only |
| Q-12 | Future: daemon so sessions survive Grimoire quitting? | post-MVP | Not in MVP ([ADR-0010](decisions/0010-session-lifetime-and-resume.md)) | Deferred |
| Q-13 | Grimoire name/logo glyph and exact palette tuning | M1 | `✦` + palette in tui-spec | **Answered 2026-12-04:** `✦` with the tui-spec palette; tune later if needed |
| Q-14 | Should task artifacts ever be committable (e.g. a `docs/tasks/` export) for team sharing? | post-MVP | No | Deferred |
| Q-15 | Branch naming when the ticket type is unknown or the title is non-ASCII | M3 | `task/<key>-<ascii-slug>` | **Answered 2026-12-04:** unknown type → `task/`; non-ASCII is dropped from the slug |
| Q-16 | Should secrets ever move to an OS keystore (Keychain backend behind `ports.Secrets`), e.g. for team or enterprise use? | post-MVP | No: plaintext file per [ADR-0012](decisions/0012-credentials-in-config-files.md) | Deferred |
| Q-17 | Offer "Sign in with Atlassian" (OAuth through Atlassian's MCP server) in addition to API tokens, e.g. if a company blocks API tokens? | post-MVP | API token only in MVP | Deferred |
| Q-18 | Claude Code shows a "trust this folder" dialog the first time it starts in a new path, so every new worktree shows it once. Accept that, or guide the user to trust the worktree root once (if Claude supports parent-directory trust)? Grimoire must not write Claude's config itself. | M2 | Accept the dialog inside the PTY; investigate parent trust in M2 | **Answered 2026-12-04:** let the dialog show inside the PTY (once per worktree); Grimoire never writes Claude's config |
