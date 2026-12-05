package ports

import (
	"context"
	"io"
	"os"

	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// Size is a terminal size in cells.
type Size struct{ Cols, Rows int }

// LaunchSpec is how to start a runtime process.
type LaunchSpec struct {
	Argv []string
	Env  []string // full environment; nil = inherit
	Dir  string
}

// LaunchRequest is what the app knows about a session when launching it.
type LaunchRequest struct {
	SessionID string
	Resume    bool
	EnvID     string
	TaskKey   string
	TaskTitle string
	TaskDir   string // <repo>/.grimoire/tasks/<KEY>
	Worktree  string // cwd
	Branch    string
	// RuntimeDir is ~/.grimoire/runtime/sessions/<id>/ (scratch files).
	RuntimeDir string
	// HookCommand is the absolute argv prefix for the hook bridge, e.g.
	// ["/usr/local/bin/grimoire", "hook"]; the event name is appended.
	HookCommand []string
	// ProtectedPaths are files the runtime must not read or edit (secrets).
	ProtectedPaths []string
	ExtraArgs      []string
	// Env holds extra variables (GRIMOIRE_*) added to the inherited environment.
	Env []string
	// Workflow is the task's effective workflow; the runtime turns its stages
	// into skills (nil = no skills).
	Workflow *workflow.Effective
}

// SessionRuntime is the part of Runtime used to launch and observe sessions.
type SessionRuntime interface {
	Runtime
	// Launch prepares per-session files (settings, system prompt) under
	// req.RuntimeDir and returns the command for a new or resumed session.
	Launch(ctx context.Context, req LaunchRequest) (LaunchSpec, error)
	// ParseHookEvent turns one recorded hook line into a domain event.
	ParseHookEvent(hook string, payload []byte) (session.Event, bool)
}

// Process is a running child attached to a PTY.
type Process interface {
	io.ReadWriter
	Resize(Size) error
	// Signal sends sig to the child's whole process group.
	Signal(sig os.Signal) error
	// Wait blocks until exit and returns the exit code (-1 if killed by a signal).
	Wait() (int, error)
	Pid() int
	Close() error
}

// ProcessHost starts processes in PTYs.
type ProcessHost interface {
	Start(spec LaunchSpec, size Size) (Process, error)
}

// Key is a key press in a runtime-neutral encoding. Code and Mod use the
// same values as Bubble Tea v2 / ultraviolet key events.
type Key struct {
	Code rune
	Text string
	Mod  int
}

// Cursor is the terminal cursor position (0-based) and visibility.
type Cursor struct {
	X, Y    int
	Visible bool
}

// Terminal is a VT emulator for one session, independent of Bubble Tea.
type Terminal interface {
	io.Writer // program output
	// Responses yields bytes to send back to the program: encoded keys,
	// pastes and replies to terminal queries. Must be drained continuously.
	Responses() io.Reader
	Resize(Size)
	Render() string // the screen as ANSI-styled lines
	Cursor() Cursor
	Title() string
	// InSyncFrame reports a synchronized update in progress (don't render).
	InSyncFrame() bool
	SendKey(Key)
	Paste(text string)
	Close() error
}

// TerminalFactory creates emulators.
type TerminalFactory interface {
	NewTerminal(size Size) Terminal
}

// WorktreeRequest describes the worktree a task needs.
type WorktreeRequest struct {
	Repo, Path, Branch, Base string
}

// Worktrees manages git worktrees.
type Worktrees interface {
	// EnsureWorktree creates the worktree (new branch from base, or existing
	// branch) or reuses a valid existing one. created reports a new checkout.
	EnsureWorktree(ctx context.Context, req WorktreeRequest) (created bool, err error)
}

// TaskStore persists task.yaml and the task folder.
type TaskStore interface {
	TaskDir(repo, key string) (string, error)
	ListTasks(repo string) ([]task.Task, error)
	GetTask(repo, key string) (task.Task, error)
	CreateTask(repo string, t task.Task) error
	SaveTask(repo string, t task.Task) error
	// WriteArtifact writes a Grimoire-owned file (e.g. ticket.md) into the task folder.
	WriteArtifact(repo, key, name, content string) error
	// ReadArtifact reads a file from the task folder (fs.ErrNotExist if absent).
	ReadArtifact(repo, key, name string) ([]byte, error)
	// CopyIntoWorktree copies listed untracked files from repo to worktree,
	// skipping missing ones. Returns the files copied.
	CopyIntoWorktree(repo, worktree string, files []string) ([]string, error)
}

// SessionStore persists tasks/<KEY>/sessions/<id>.yaml.
type SessionStore interface {
	SaveSession(repo string, s session.Session) error
	ListSessions(repo, key string) ([]session.Session, error)
}

// HookLine is one raw line recorded by the hook bridge.
type HookLine struct {
	Hook    string
	Payload []byte
}

// EventLog gives access to the per-session hook event files.
type EventLog interface {
	// RuntimeDir returns (and creates) ~/.grimoire/runtime/sessions/<id>/.
	RuntimeDir(sessionID string) (string, error)
	// ReadNew returns lines appended since the previous call for sessionID.
	ReadNew(sessionID string) ([]HookLine, error)
	// SkipExisting makes ReadNew ignore lines already in the file.
	SkipExisting(sessionID string)
	// WriteFile writes a Grimoire-owned file into the session's runtime dir.
	WriteFile(sessionID, name string, data []byte) error
}
