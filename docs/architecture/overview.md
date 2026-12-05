# Architecture Overview

## Process model

```text
 user's terminal (iTerm2, Ghostty, Terminal.app, …)
 └── grimoire  (single Go process, Bubble Tea program, alt-screen)
     ├── TUI (presentation)
     ├── SessionManager
     │   ├── Session ESM-123 ── PTY master ⇄ claude (child, cwd=worktree ESM-123)
     │   │                     └── VT emulator (screen buffer, scrollback)
     │   └── Session ESM-130 ── PTY master ⇄ claude (child, cwd=worktree ESM-130)
     ├── HookEventWatcher  ← ~/.grimoire/runtime/sessions/<id>/events.jsonl
     ├── FS watcher        ← <repo>/.grimoire/tasks/** (artifacts, task.yaml)
     └── Integration clients (Jira HTTP, …)

 claude (child) ── runs hooks ──> `grimoire hook <event>` (short-lived) ──> appends events.jsonl
```

- **One long-lived process.** Claude Code children are tied to Grimoire's lifetime. Persistence across restarts comes from native `claude --resume` ([ADR-0010](../decisions/0010-session-lifetime-and-resume.md)).
- **No server or daemon** in the MVP. The hook bridge uses append-only files ([ADR-0006](../decisions/0006-session-status-via-hooks.md)).
- `grimoire hook …` is a **hidden internal subcommand**. It's machine-facing plumbing, so the TUI-first principle still holds.

## Layers

```text
┌──────────────────────────────────────────────────────────┐
│ presentation   internal/tui         Bubble Tea models     │  no business logic
├──────────────────────────────────────────────────────────┤
│ application    internal/app/...     use cases / services  │  orchestrates domain + ports
├──────────────────────────────────────────────────────────┤
│ domain         internal/domain/...  entities, rules       │  pure Go, no I/O
├──────────────────────────────────────────────────────────┤
│ ports          internal/ports       interfaces            │  Runtime, Tracker, Store, Git, Secrets, PTY
├──────────────────────────────────────────────────────────┤
│ adapters       internal/adapters/…  claude, jira, fsstore, git, filesecrets, pty, vt │
└──────────────────────────────────────────────────────────┘
```

**Dependency rules** (enforced by a test that checks imports, e.g. with `go list -deps`):

1. `domain` imports nothing from `internal/` except other `domain` packages.
2. `app` imports `domain` and `ports` only. It never imports `adapters` or `tui`.
3. `tui` imports `app`, `domain` (read-only view types), and `ports` types. It **never** imports `adapters`.
4. `adapters` implement `ports` and may import `domain`.
5. Only `cmd/grimoire` (the composition root) wires adapters into app services.
6. Nothing outside `adapters/claude` mentions "claude", Claude flags, or Claude file formats.

## Package layout

```text
grimoire/
├── cmd/grimoire/main.go            # composition root; `grimoire` → TUI, `grimoire hook` → hook bridge
├── internal/
│   ├── domain/
│   │   ├── environment/            # Environment, ProjectConfig
│   │   ├── task/                   # Task, TaskState, lifecycle rules
│   │   ├── session/                # Session, ProcessState, ActivityState
│   │   ├── workflow/               # Workflow, Stage, resolution/merge, validation, state machine
│   │   ├── ticket/                 # Ticket (value object)
│   │   └── plugin/                 # PluginInfo, Recommendation
│   ├── ports/                      # interfaces (see below)
│   ├── app/
│   │   ├── environments/           # register, load, list, detect-from-cwd
│   │   ├── tickets/                # list/search/fetch via Tracker
│   │   ├── tasks/                  # start/resume/finish task, preflight
│   │   ├── sessions/               # SessionManager: spawn, attach, switch, terminate, resume
│   │   ├── workflows/              # effective workflow, approvals, stage progression
│   │   ├── plugins/                # discovery, analysis, recommendation, install
│   │   └── events/                 # hook-event ingestion → domain events
│   ├── adapters/
│   │   ├── claude/                 # Runtime impl: launch spec, plugin generation, hooks settings, resume
│   │   ├── pty/                    # creack/pty process host
│   │   ├── vt/                     # VT emulator wrapper → renderable cells
│   │   ├── fsstore/                # YAML/MD persistence, atomic writes, path validation
│   │   ├── git/                    # git CLI: worktree add/remove, status, diff, exclude
│   │   ├── jira/                   # Tracker impl
│   │   ├── linear/                 # Tracker impl (M6)
│   │   ├── github/                 # (M6)
│   │   └── filesecrets/            # Secrets impl: ~/.grimoire/secrets.yaml (0600) + env: refs
│   ├── tui/
│   │   ├── root.go                 # root model, mode (NAV/TERM), routing, layout
│   │   ├── layout/                 # responsive split computation
│   │   ├── components/             # list, tabs, statusbar, modal, terminal view, markdown view
│   │   ├── screens/                # tickets, sessions, workflows, plugins, settings, onboarding
│   │   ├── keys/                   # keymaps, prefix handling
│   │   └── theme/                  # Lip Gloss tokens
│   └── buildinfo/                  # version
├── assets/
│   ├── workflows/                  # built-in global workflows (embedded via go:embed, copied on init)
│   └── templates/                  # project.yaml, memory/*.md, skill template
├── schemas/                        # JSON Schemas for every YAML file
├── docs/
└── go.mod
```

## Key ports (interfaces)

```go
// ports/runtime.go: the coding-agent runtime (Claude Code is one implementation)
type Runtime interface {
    Name() string
    Detect(ctx context.Context) (RuntimeInfo, error)              // version, path
    PrepareEnvironment(ctx context.Context, env EnvContext) error  // e.g. generate skills plugin
    LaunchSpec(ctx context.Context, req LaunchRequest) (LaunchSpec, error) // argv, env, cwd
    ResumeSpec(ctx context.Context, req ResumeRequest) (LaunchSpec, error)
    ParseHookEvent(raw []byte) (session.Event, error)
}

type LaunchSpec struct { Argv []string; Env []string; Dir string }

// ports/pty.go
type ProcessHost interface {
    Start(spec LaunchSpec, size Size) (Process, error)
}
type Process interface {
    io.ReadWriter
    Resize(Size) error
    Signal(os.Signal) error
    Wait() (exitCode int, err error)
    Pid() int
}

// ports/terminal.go: VT emulation, independent of Bubble Tea
type Terminal interface {
    Write(p []byte) (int, error)   // feed PTY output
    Resize(Size)
    Snapshot() Screen              // cells + cursor + modes, for rendering
    Title() string
}

// ports/tracker.go
type Tracker interface {
    Name() string
    Test(ctx context.Context) error
    ListAssigned(ctx context.Context, q TicketQuery) ([]ticket.Ticket, error)
    Get(ctx context.Context, key string) (ticket.Ticket, error)
}

// ports/store.go: one interface per aggregate keeps fakes simple
type EnvironmentStore interface { /* List, Get, Register, SaveProject */ }
type TaskStore interface        { /* Get, List, Create, SaveState, WriteArtifact, ReadArtifact */ }
type SessionStore interface     { /* Save, List(taskKey), Get */ }
type WorkflowSource interface   { /* LoadGlobal, LoadLocal */ }

// ports/git.go
type Git interface {
    RepoRoot(path string) (string, error)
    WorktreeAdd(repo, path, branch, base string) error
    WorktreeRemove(repo, path string, force bool) error
    Status(dir string) (Status, error)
    Diff(dir, base string) (string, error)
    EnsureInfoExclude(repo, pattern string) (changed bool, err error)
}

// ports/secrets.go
type Secrets interface { Get(ref string) (string, error); Set(ref, value string) error; Delete(ref string) error }
```

## TUI ↔ application contract

- The TUI calls app services **only through `tea.Cmd`s**, never synchronously inside `Update`.
- App services publish **domain events** (`SessionOutput`, `SessionActivityChanged`, `StageStateChanged`, `ArtifactWritten`, …) on a channel. A single `tea.Cmd` pump turns them into `tea.Msg`s.
- PTY output is **not** sent as a message per chunk. The session goroutine feeds the VT emulator and sets a dirty flag, and the TUI re-renders the visible terminal on a ticker (~30–60 fps, only when dirty). See [session-runtime.md](session-runtime.md).

## Technology choices

| Concern | Choice | Notes |
|---|---|---|
| Language | Go (latest stable) | [ADR-0001](../decisions/0001-go-bubbletea.md) |
| TUI | Bubble Tea v2 + Lip Gloss v2 + Bubbles v2 | v2 is stable; its keyboard enhancements are needed for faithful key forwarding (Shift+Enter etc.) |
| PTY | `github.com/creack/pty` | macOS/Linux |
| VT emulator | `charm.land/cvt` (successor of the deprecated `x/vt`), leaning per M0; fallback `github.com/hinshun/vt10x` | [Q-01](../open-questions.md), [M0-report](../roadmap/M0-report.md) |
| YAML | `gopkg.in/yaml.v3` (or `goccy/go-yaml`) | Must keep comments when round-tripping user-edited files? → [Q-08](../open-questions.md) |
| Schema validation | `github.com/santhosh-tekuri/jsonschema/v6` | Schemas in `/schemas`, embedded |
| Secrets | Local file `~/.grimoire/secrets.yaml` (0600) + `env:` refs | [ADR-0012](../decisions/0012-credentials-in-config-files.md). A Keychain backend can be added behind `ports.Secrets` later. |
| FS watching | `github.com/fsnotify/fsnotify` | |
| Markdown render | `github.com/charmbracelet/glamour` | Plan tab artifact viewer |
| Git | `git` CLI via `os/exec` | Not go-git; worktree support has to match real git |
| Testing | `go test`, `teatest` for TUI golden tests | |
