package ports

import (
	"context"
	"io"
	"os"
	"time"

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

// SpecsAccess tells a session where the living specs are (ADR-0015).
type SpecsAccess struct {
	// Dir is <repo>/.grimoire/specs (private; always set when available).
	Dir string
	// ExternalDir is the validated absolute path of project.yaml
	// specs.external_dir inside the worktree ("" = not configured or invalid).
	ExternalDir string
	// Notice explains why a configured external folder is ignored.
	Notice string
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
	// MemoryFiles are the environment's memory files, offered as context.
	MemoryFiles []string
	// Specs locates the living specs; the zero value means none.
	Specs     SpecsAccess
	ExtraArgs []string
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
	// FileReference is how a prompt refers to path (a file or directory,
	// relative to the session's cwd), or to its lines from..to when from > 0.
	// ok is false when path can't be referenced safely: the text would be
	// ambiguous, or could act as input (control characters).
	FileReference(path string, from, to int) (ref string, ok bool)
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
	// SendWheel sends a wheel event at cell (x, y); nothing is sent unless
	// the program enabled mouse reporting.
	SendWheel(x, y int, up bool)
	// Scroll reports what scrolling the program supports.
	Scroll() ScrollState
	// RenderScrolled renders the screen moved up by offset lines of
	// main-screen scrollback (offset 0 = Render()).
	RenderScrolled(offset int) string
	Close() error
}

// ScrollState says how a session can be scrolled.
type ScrollState struct {
	Mouse      bool // the program enabled mouse reporting (it scrolls itself)
	AltScreen  bool // the program draws on the alternate screen (no scrollback)
	Scrollback int  // main-screen lines scrolled off the top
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
	// RemoveWorktree removes a clean worktree (never forced: git refuses a
	// worktree with changes).
	RemoveWorktree(ctx context.Context, repo, path string) error
	// DeleteBranch deletes a local branch; force deletes it even when it
	// isn't merged.
	DeleteBranch(ctx context.Context, repo, branch string, force bool) error
}

// FileChange is one `git status` entry.
type FileChange struct {
	Code string // two-letter porcelain status, e.g. " M", "??", "A "
	Path string
}

// FileKind tells what a changed path is.
type FileKind string

// The kinds of changed path.
const (
	KindFile      FileKind = "file"
	KindSymlink   FileKind = "symlink"
	KindSubmodule FileKind = "submodule"
)

// ChangedFile is one file changed on a branch against its base.
type ChangedFile struct {
	Path    string
	OldPath string // set for renames and copies
	// Status is one letter: A added, M modified, D deleted, R renamed,
	// C copied, T type changed, or ? untracked.
	Status   string
	Added    int // added lines (0 for binary files and submodules)
	Removed  int
	Binary   bool
	Kind     FileKind
	ModeOnly bool // only the file mode changed
	// CountsUnknown means Added and Removed were not counted (a large
	// untracked file, or the budget for counting ran out); the counts of the
	// whole-file view tell once the file is opened.
	CountsUnknown bool
}

// Line marks in a FileView.
const (
	MarkSame    = " "
	MarkAdded   = "+"
	MarkRemoved = "-"
	// MarkGap stands for unchanged lines left out of a ViewChanges view; its
	// Old and New are the first line numbers after the gap, and Text is empty.
	MarkGap = "~"
)

// FileLine is one line of a whole-file view.
type FileLine struct {
	Mark string // MarkSame, MarkAdded, MarkRemoved or MarkGap
	Old  int    // line number in the base version (0 for an added line)
	New  int    // line number in the current version (0 for a removed line)
	Text string // without the line ending (CRLF included)
}

// ViewMode says how much of a changed file a FileView loads.
type ViewMode string

// The view modes.
const (
	// ViewAuto loads the whole file within the normal view limits.
	ViewAuto ViewMode = ""
	// ViewWhole loads the whole file within the higher on-demand limits.
	ViewWhole ViewMode = "whole"
	// ViewChanges loads only the changed lines with a few lines of context,
	// with MarkGap lines between them.
	ViewChanges ViewMode = "changes"
)

// FileView is one changed file shown in full, with its changes marked and
// removed lines in place. When the file can't be shown as text, Lines is
// empty and one of the other fields says why.
type FileView struct {
	Path       string
	Mode       ViewMode // what was loaded
	Lines      []FileLine
	Binary     bool
	Deleted    bool
	TooLarge   bool
	Size       int64  // bytes, when known
	TotalLines int    // lines of a too-large file (0 = unknown)
	Note       string // a one-line description in place of content
	// For a too-large file: the limit it is over (one of the two is set), and
	// whether ViewWhole or ViewChanges would load it.
	LimitLines     int
	LimitBytes     int64
	CanLoadWhole   bool
	CanLoadChanges bool
}

// BranchState describes a branch relative to its upstream and base.
type BranchState struct {
	Exists   bool
	Upstream string // e.g. origin/feat/x ("" = never pushed)
	Ahead    int    // commits not on the upstream
	Behind   int
	// Unmerged is the number of commits not reachable from base (-1 =
	// base didn't resolve).
	Unmerged int
	// Base is the ref Unmerged was counted against (e.g. main when the
	// configured origin/main doesn't exist).
	Base string
}

// Changes reads a worktree's changes (read-only).
type Changes interface {
	// Status lists uncommitted changes, including untracked files.
	Status(ctx context.Context, dir string) ([]FileChange, error)
	// ChangedFiles lists every file changed against the merge-base with base
	// (committed, uncommitted and untracked), sorted by path, without reading
	// their content. resolved is the ref actually used ("" when base didn't
	// resolve and only uncommitted and untracked files are listed).
	ChangedFiles(ctx context.Context, dir, base string) (files []ChangedFile, resolved string, err error)
	// FileView returns f whole (or, with ViewChanges, its changed lines),
	// with its changes against the merge-base marked. It never reads outside
	// dir, never follows a symlink, and does not return the content of a file
	// over the limits of mode.
	FileView(ctx context.Context, dir, base string, f ChangedFile, mode ViewMode) (FileView, error)
	// BranchState reports upstream/base information for branch in repo.
	BranchState(ctx context.Context, repo, branch, base string) (BranchState, error)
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
	// ListArtifacts lists the files in the task folder (names, sorted).
	ListArtifacts(repo, key string) ([]string, error)
	// AppendActivity appends one entry to the task's activity log.
	AppendActivity(repo, key string, e task.ActivityEntry) error
	// ReadActivity returns the task's activity log, oldest first.
	ReadActivity(repo, key string) ([]task.ActivityEntry, error)
}

// SessionStore persists tasks/<KEY>/sessions/<id>.yaml.
type SessionStore interface {
	SaveSession(repo string, s session.Session) error
	ListSessions(repo, key string) ([]session.Session, error)
}

// HookLine is one raw line recorded by the hook bridge.
type HookLine struct {
	At      time.Time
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
	// ReadFile reads a file from the session's runtime dir.
	ReadFile(sessionID, name string) ([]byte, error)
	// ReadAll returns every recorded line (for the Activity timeline).
	ReadAll(sessionID string) ([]HookLine, error)
}
