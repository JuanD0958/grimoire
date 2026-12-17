// Package ports declares the interfaces the application layer depends on.
// Adapters implement them; only cmd/grimoire wires adapters to services.
//
// M1 contains only the ports needed for the foundation; later milestones
// extend them (see docs/architecture/overview.md).
package ports

import (
	"context"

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
	// BuiltinStatus compares the seeded built-in folders with this release.
	BuiltinStatus() ([]BuiltinStatus, error)
	// UpdateBuiltin backs up a seeded built-in folder and replaces it with
	// this release's version; it returns the backup path.
	UpdateBuiltin(id string) (string, error)
	// CustomWorkflows lists the global folders that carry the custom marker.
	CustomWorkflows() ([]CustomWorkflow, error)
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
