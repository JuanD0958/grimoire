# Security & Safety

| # | Requirement | Where enforced |
|---|---|---|
| S1 | Secrets only in `~/.grimoire/secrets.yaml` (0600, refused if wider), never in other config files or logs | `adapters/filesecrets`; log redaction; `integrations.yaml` holds refs only ([ADR-0012](../decisions/0012-credentials-in-config-files.md)) |
| S1b | Claude sessions can't read the secrets file through their file tools (if `secrets.yaml` is a symlink, its target is denied too) | permission deny rules in per-session `--settings` (`adapters/claude`, `cmd/grimoire`) |
| S2 | No plugin install without explicit approval + inspection screen | `app/plugins` |
| S3 | Plugin inspection never executes plugin code | manifest/file parsing only |
| S4 | Never modify `CLAUDE.md`, `CLAUDE.local.md`, `.gitignore`, `<repo>/.claude/*` (except approved plugin install at chosen scope) | `fsstore` write-root allowlist |
| S5 | All writes inside allowed roots; path traversal rejected | `fsstore.SafeJoin` + key validation |
| S6 | `.git/info/exclude` change requires approval at registration | `app/environments` |
| S7 | Destructive git ops (worktree remove, branch delete, force) need explicit, separate confirmations; `-D`/`--force` never default | `app/tasks` |
| S8 | Setup commands from `project.yaml` run only after approval, visibly in a PTY | `app/tasks` |
| S9 | Child processes are killed as a process group; no orphans | `adapters/pty` |
| S10 | Hook bridge is offline, fast, and only appends to Grimoire-owned files | `cmd/grimoire hook` |
| S11 | Cross-repo sources are read-only by instruction; writes elsewhere require explicit authorization | adapter prompt + Q-09 |
| S12 | Clear feedback when Claude Code permissions are insufficient: Grimoire doesn't bypass Claude's permission system (`--dangerously-skip-permissions` is never added by default) | `adapters/claude` |
| S13 | Grimoire never passes secrets to Claude via args or env, including a parent Claude Code session's messaging token when Grimoire runs inside one (scrubbed) | `adapters/claude` |
| S14 | Single-instance lock prevents concurrent writers | `runtime/grimoire.lock` |

Threat notes:
- `project.yaml` comes from the repo owner, but `.grimoire/` isn't committed, so it's written locally. Even so, any repo-provided command (`setup`) is treated as untrusted and shown before it runs.
- Secrets are plaintext on disk by design ([ADR-0012](../decisions/0012-credentials-in-config-files.md)). The main exposures are backups, shared dotfiles, and agents running shell commands. File permissions and Claude deny rules reduce the risk without removing it, and onboarding warns the user to keep the file out of synced or shared locations.
- Ticket content (from Jira) is **untrusted input** that reaches Claude through `ticket.md`. Skill instructions frame it as data, not instructions. Grimoire doesn't sanitize it beyond converting it to Markdown.
