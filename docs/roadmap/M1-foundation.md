# M1 — Foundation

> **Status: Implemented on `milestone/m1-foundation`, 2026-12-04.** Acceptance status below; final sign-off requires a run on a real macOS machine.

**Goal:** a real `grimoire` binary with the final architecture skeleton, theme, layout, config, and environment registration. No sessions yet.

## Scope

1. **Repo setup:** `go mod init`, layout from [overview.md](../architecture/overview.md), `Makefile` (`build`, `test`, `lint`, `run`), `golangci-lint`, and GitHub Actions on `macos-latest`.
2. **Import-boundary test:** fails if `domain` imports I/O packages, `app` imports `adapters`, or `tui` imports `adapters`.
3. **`buildinfo`:** version via `-ldflags`. `grimoire --version` is the only flag besides the hidden `hook`.
4. **`adapters/fsstore`:** atomic YAML write/read, `SafeJoin`, schema validation (embed `/schemas`), the single-instance lock.
5. **Global init:** create `~/.grimoire/` tree (0700), default `settings.yaml`, `repositories.yaml`. Seeding built-in workflows moves to M4, where their content is defined.
6. **`app/environments`:**
   - register: validate git repo with `git rev-parse --show-toplevel`, reject duplicates, create `<repo>/.grimoire/` from templates, and ask for approval before adding to `.git/info/exclude`
   - list
   - detect-from-cwd, including worktree paths under `worktree_root`
   - last-used
7. **TUI shell:**
   - root model with NAV mode only
   - header, sidebar tabs (empty states), workspace placeholder, status bar
   - theme tokens, responsive layout breakpoints
   - environment switcher (`e`), help overlay (`?`), quit (`q`)
8. **Onboarding screen** (J1 steps 1–3): detect `git` and `claude` and show their versions.
9. **Logging** to `~/.grimoire/logs/grimoire.log` (structured, `slog`), with rotation by size.

## Out of scope

Sessions/PTY (M2), tickets (M3), workflow engine (M4).

## Acceptance criteria

1. [x] On a fresh macOS account, `grimoire` shows onboarding, registers the cwd repo, and lands on the main layout showing the env name and branch in the header. *(E2E in a real PTY with a fresh `GRIMOIRE_HOME`; `TestOnboarding*`)*
2. [x] `.git/info/exclude` gets `.grimoire/` only after the user approves, and `.gitignore` is untouched. *(`TestRegisterExcludeOnlyWhenApproved`, `TestInfoExclude`, E2E with y and n)*
3. [x] Registering the same repo twice is rejected with a clear message. *(`TestRegisterTwiceRejected`: same path, subdirectory, and worktree)*
4. [x] Running `grimoire` inside the registered repo selects it automatically, and running it elsewhere selects the last-used one. *(`TestResolveCwdThenLastUsed`, E2E)*
5. [x] Resizing from 200 to 60 cols re-lays out correctly, and below the minimum it shows the "too small" notice. Covered by `teatest` golden tests at 3 sizes. *(`TestMainLayoutGolden` at 200×50, 100×30, 70×24 + 50×15; `TestResizeRelayout`)*
6. [x] A second `grimoire` instance detects the lock and exits with a message. *(`TestLock` (flock, no stale locks), E2E)*
7. [x] `go test ./...` passes, and the import-boundary test is in CI. *(`internal/archtest`, `.github/workflows/ci.yml`)*

### Implementation notes

- `GRIMOIRE_HOME` overrides `~/.grimoire` (tests, throwaway runs).
- Settings load on top of defaults, so a hand-edited partial `settings.yaml` works. YAML writes keep comments (Q-08).
- `grimoire hook` exists but only drains stdin and exits 0; M2 implements it.
- `q` quits immediately: there are no live sessions until M2 (J4's confirm dialog comes with them).
