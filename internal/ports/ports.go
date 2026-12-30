// Package ports declares the interfaces the application layer depends on.
// Adapters implement them; only cmd/grimoire wires adapters to services.
//
// M1 contains only the ports needed for the foundation; later milestones
// extend them (see docs/architecture/overview.md).
package ports

import (
	"context"
	"errors"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// RepoInfo describes the git repository that contains a path.
type RepoInfo struct {
	// TopLevel is the working tree root containing the path (may be a worktree).
	TopLevel string
	// MainCheckout is the main working tree (parent of the common git dir).
	MainCheckout string
	// IsWorktree is true when TopLevel is a linked worktree, not the main checkout.
	IsWorktree bool
}

// Git wraps the git CLI.
type Git interface {
	Version(ctx context.Context) (string, error)
	RepoInfo(ctx context.Context, path string) (RepoInfo, error)
	CurrentBranch(ctx context.Context, dir string) (string, error)
	DefaultBranch(ctx context.Context, repo string) (string, error)
	// InfoExcludePath returns the path of the repo's shared info/exclude file.
	InfoExcludePath(ctx context.Context, repo string) (string, error)
	InfoExcludeHas(ctx context.Context, repo, pattern string) (bool, error)
	AddInfoExclude(ctx context.Context, repo, pattern string) error
	// ValidBranch reports why name isn't a usable branch name (nil when it is).
	ValidBranch(ctx context.Context, repo, name string) error
	// BranchExists reports whether a local branch called name exists.
	BranchExists(ctx context.Context, repo, name string) (bool, error)
	// RemoteURL returns the fetch URL of the remote called name, or "" when
	// the repository has no such remote. An ssh host alias is resolved to
	// the real host, so callers can recognise the code host.
	RemoteURL(ctx context.Context, repo, name string) (string, error)
}

// RuntimeInfo is the result of detecting a coding runtime.
type RuntimeInfo struct {
	Name       string
	Path       string
	Version    string
	MinVersion string
	Supported  bool // Version >= MinVersion
}

// Runtime is the coding-agent runtime. M1 only needs detection; launch/resume
// and hook parsing arrive in M2.
type Runtime interface {
	Name() string
	Detect(ctx context.Context) (RuntimeInfo, error)
}

// EnvironmentStore persists the registry and per-repo project data.
type EnvironmentStore interface {
	LoadRegistry() (environment.Registry, error)
	SaveRegistry(environment.Registry) error
	// ProjectExists reports whether <repo>/.grimoire/project.yaml exists.
	ProjectExists(repo string) (bool, error)
	// InitProject creates <repo>/.grimoire/ (project.yaml, memory/, tasks/).
	// It never overwrites existing files.
	InitProject(repo string, p environment.ProjectConfig) error
	LoadProject(repo string) (environment.ProjectConfig, error)
	// SaveProject rewrites project.yaml, keeping the user's comments.
	SaveProject(repo string, p environment.ProjectConfig) error
	// MemoryFiles lists the absolute paths of <repo>/.grimoire/memory/*.md.
	MemoryFiles(repo string) ([]string, error)
}

// SettingsStore loads settings.yaml.
type SettingsStore interface {
	LoadSettings() (config.Settings, error)
}

// WorkflowSource loads workflow definitions (global and repo-local).
type WorkflowSource interface {
	ListGlobalWorkflows() ([]string, error)
	LoadGlobalWorkflow(id string) (*workflow.Loaded, error)
	ListLocalWorkflows(repo string) ([]string, error)
	LoadLocalWorkflow(repo, id string) (*workflow.Loaded, error)
	ScaffoldOverride(repo, id string) (string, error)
	// LocalWorkflowPath returns the path of the repo's workflow.yaml for id,
	// or "" when id can't name a folder under the repo's workflows. It does
	// not check that the file exists.
	LocalWorkflowPath(repo, id string) string
	// BuiltinStatus compares the seeded built-in folders with this release.
	BuiltinStatus() ([]BuiltinStatus, error)
	// UpdateBuiltin backs up a seeded built-in folder and replaces it with
	// this release's version; it returns the backup path.
	UpdateBuiltin(id string) (string, error)
	// CustomWorkflows lists the global folders that carry the custom marker.
	CustomWorkflows() ([]CustomWorkflow, error)
	// ShadowedProtected reports the home or repo folders that carry the id
	// of a protected workflow. They are ignored; the report lets the UI say so.
	ShadowedProtected(repo string) ([]ShadowedWorkflow, error)
}

// ShadowedWorkflow is a protected workflow id that a folder tries to shadow.
type ShadowedWorkflow struct {
	ID   string
	Home bool // ~/.grimoire/workflows/<id> exists
	Repo bool // <repo>/.grimoire/workflows/<id> exists
}

// CustomWorkflow is a global workflow folder marked as the developer's own.
type CustomWorkflow struct {
	ID           string
	BuiltinClash bool // this release also ships a built-in with the same id
}

// Built-in folder states.
const (
	BuiltinCurrent  = "current"  // same as this release
	BuiltinOutdated = "outdated" // an unmodified older release: safe to update
	BuiltinModified = "modified" // edited locally (update backs it up)
)

// BuiltinStatus is one seeded built-in workflow folder (or _protocols).
type BuiltinStatus struct {
	ID      string
	State   string
	Changed []string // files that differ from this release
}

// ErrBadHistory is returned when a workflow's install history index is
// unreadable or invalid.
var ErrBadHistory = errors.New("history index is invalid")

// InstalledWorkflow is what is installed under ~/.grimoire/workflows/<id>/.
type InstalledWorkflow struct {
	Exists bool
	// Custom is true when the folder carries a valid custom marker.
	Custom bool
	// Builtin is true for a seeded built-in folder: it has the built-in
	// manifest and no custom marker. The manifest is not part of Snapshot.
	Builtin bool
	// Snapshot holds the folder's files without the marker.
	Snapshot workflow.Snapshot
	// Version is workflow_version as written (may be empty or not semver).
	Version string
	// Stages are the stage ids listed in workflow.yaml.
	Stages []string
	// Index is .history/<id>/index.yaml, newest first (HasIndex false when
	// the file does not exist).
	Index    []workflow.HistoryEntry
	HasIndex bool
}

// InstallCommit is everything Commit needs, already decided by the app layer.
type InstallCommit struct {
	ID string
	// Files is the new folder's content, stamped, without the marker.
	Files workflow.Snapshot
	// Version is the workflow_version Files must carry; Commit checks the
	// stamped workflow.yaml before writing anything.
	Version string
	// PreviousDir is the .history/<id>/ folder name for the currently
	// installed folder, which Commit copies there (marker excluded). Empty
	// for a new workflow.
	PreviousDir string
	// Index is the complete new index, newest first.
	Index []workflow.HistoryEntry
	// Prune lists history folder names to remove once the install is done.
	Prune []string
	// FromBuiltin says the installed folder is a seeded built-in that this
	// install turns into a custom copy: Commit also moves a full copy of it
	// to workflows/.backup/ and keeps its manifest out of the history.
	FromBuiltin bool
}

// WorkflowInstaller is the disk side of installing a draft as a custom
// workflow (ADR-0016): reading drafts and history, and the all-or-nothing
// write. Decisions (versions, ids, retention, warnings) are the app's.
type WorkflowInstaller interface {
	// ReadDraft reads a draft folder into a snapshot. A draft with issues
	// has an empty snapshot.
	ReadDraft(dir string) (workflow.Snapshot, []workflow.DraftIssue, error)
	// DraftInfo returns the id and stage ids declared by a snapshot's
	// workflow.yaml, and the workflow.yaml keys a draft may not use.
	DraftInfo(s workflow.Snapshot) (id string, stages []string, issues []workflow.DraftIssue)
	// LintSnapshot runs the workflow linter on a snapshot.
	LintSnapshot(s workflow.Snapshot) ([]workflow.Finding, error)
	// BuiltinIDs lists the workflow ids this release ships.
	BuiltinIDs() ([]string, error)
	// Installed reads the installed folder and its history for id.
	Installed(id string) (InstalledWorkflow, error)
	// HistoryVersion reads .history/<id>/<dirName>/.
	HistoryVersion(id, dirName string) (workflow.Snapshot, error)
	// Commit writes the new version atomically: on any error the installed
	// folder, the history and the index are as they were. Warnings are
	// problems after the commit (for example a pruned folder that could not
	// be removed).
	Commit(c InstallCommit) (warnings []string, err error)
}

// AuditStore reads and writes the audit records under ~/.grimoire/audits
// (ADR-0019) and parses the output of an audit session.
type AuditStore interface {
	// ParseAudit parses and validates the bytes of an audit.yaml against its
	// schema; the semantic checks are workflow.AuditReport.Validate.
	ParseAudit(data []byte) (workflow.AuditReport, error)
	// ReadAudit returns the record of workflow id. A missing, oversized,
	// invalid, symlinked or foreign file is "no record" (ok false, no error).
	ReadAudit(id string) (rec workflow.AuditRecord, ok bool, err error)
	// WriteAudit replaces the record of rec.ID atomically.
	WriteAudit(rec workflow.AuditRecord) error
}
