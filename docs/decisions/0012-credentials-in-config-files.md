# ADR-0012: Credentials are stored in a local secrets file, not the Keychain

- **Status:** Accepted
- **Date:** 2026-12-04
- **Supersedes:** the Keychain parts of `idea.md` §6.1, and the earlier docs (integrations, security S1)

## Context
`idea.md` preferred the macOS Keychain. We weighed it against plain config files:

- **For config files:** simple, transparent, editable by hand. They behave the same on macOS, Linux, and Windows (or a separate Windows app later). No Keychain access popups on every unsigned dev rebuild. No dependency on a library that shells out to `/usr/bin/security` (which weakens the Keychain's per-app access control anyway).
- **Against:** a plaintext token on disk can leak through backups, dotfile repos, screenshots, or any process running as the user. **In Grimoire specifically, that includes the Claude Code sessions it launches**, which read untrusted ticket text and could be prompt-injected into reading the file.

## Decision
1. Integration secrets live in **one dedicated file**, `~/.grimoire/secrets.yaml`, kept apart from the other config so `config/` can be viewed, shared, or synced safely.
2. Configuration refers to secrets by reference: `token_ref: secrets:jira/work`. An **environment variable** reference (`env:GRIMOIRE_JIRA_TOKEN`) is also supported, for CI and scripting.
3. Grimoire creates the file with mode **0600** (and `~/.grimoire` with 0700). On load, it **refuses to read** a secrets file that is group- or world-readable and tells the user how to fix it (`chmod 600`), the same way SSH treats private keys.
4. **Defense in depth for agents:** every Claude Code session is launched with permission **deny** rules for `~/.grimoire/secrets.yaml` (passed through the per-session `--settings`). No secrets are ever passed to Claude in arguments, env, the system prompt, or task artifacts.
5. Secrets are never logged. Debug HTTP logging redacts `Authorization`.
6. All access still goes through the `ports.Secrets` interface. A Keychain backend (`keychain:` refs) can be added later without touching callers.

## Consequences
- One simple, portable mechanism. The guided Jira setup writes to `secrets.yaml` instead of the Keychain.
- Users must keep `~/.grimoire/secrets.yaml` out of backups and dotfile repos they share. Onboarding and the README say so.
- The deny rules cover Claude's file tools but not every shell command an agent could run, so they reduce the risk without removing it. Accepted for the MVP. Revisit if Grimoire is used by teams with stricter requirements (Q-16).
