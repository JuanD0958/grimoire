package ports

import (
	"context"

	"github.com/JuanD0958/grimoire/internal/domain/plugin"
)

// Plugin install scopes.
const (
	ScopeLocal   = "local"   // per-user, this repo (gitignored settings); default
	ScopeProject = "project" // shared, committed settings file
	ScopeUser    = "user"    // every repo
)

// PluginManager reads the runtime's curated plugin catalog and installs a
// plugin through the runtime's own CLI. It never runs plugin code to inspect.
type PluginManager interface {
	// Catalog returns the curated catalog with installed state as seen from repo.
	Catalog(ctx context.Context, repo string) ([]plugin.Plugin, error)
	// Inspect reads a catalog plugin's files and declared components.
	Inspect(ctx context.Context, repo, id string) (plugin.Inspection, error)
	// InstallCommand is the exact command Install runs (shown for approval).
	InstallCommand(id, scope string) []string
	// ScopeFile is the settings file an install at scope changes in repo.
	ScopeFile(repo, scope string) string
	// Install installs id at scope with repo as the working directory and
	// returns the CLI's output.
	Install(ctx context.Context, repo, id, scope string) (string, error)
}

// RepoScanner collects marker files from a repository (read-only).
type RepoScanner interface {
	Scan(ctx context.Context, root string) (plugin.RepoFacts, error)
}

// RecommendationStore persists the last analysis per environment
// (~/.grimoire/plugins/recommendations.yaml, regenerable).
type RecommendationStore interface {
	LoadAnalysis(envID string) (plugin.Analysis, bool, error)
	SaveAnalysis(a plugin.Analysis) error
}
