// Package plugins is Plugin Intelligence: analyze a repository, recommend
// existing runtime plugins with reasons, inspect one, and install it only
// after explicit approval (plugin-intelligence.md).
package plugins

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/plugin"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Service implements plugin use cases.
type Service struct {
	mgr      ports.PluginManager
	scan     ports.RepoScanner
	store    ports.RecommendationStore
	projects ports.EnvironmentStore
	now      func() time.Time
}

// New builds a Service.
func New(mgr ports.PluginManager, scan ports.RepoScanner, store ports.RecommendationStore, projects ports.EnvironmentStore, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{mgr: mgr, scan: scan, store: store, projects: projects, now: now}
}

// Last returns the cached analysis of env, if any.
func (s *Service) Last(ctx context.Context, env environment.Environment) (plugin.Analysis, bool, error) {
	return s.store.LoadAnalysis(env.ID)
}

// Analyze scans the main checkout, matches the curated catalog and caches
// the result.
func (s *Service) Analyze(ctx context.Context, env environment.Environment) (plugin.Analysis, error) {
	facts, err := s.scan.Scan(ctx, env.Path)
	if err != nil {
		return plugin.Analysis{}, fmt.Errorf("scan %s: %w", env.Path, err)
	}
	profile := plugin.Detect(facts)
	profile.ScannedAt = s.now().UTC().Truncate(time.Second)
	if p, err := s.projects.LoadProject(env.Path); err == nil {
		if kind, _, ok := integration.ParseTicketSource(p.Tickets.Source); ok {
			profile = profile.WithIntegrations([]string{kind})
		}
	}
	catalog, err := s.mgr.Catalog(ctx, env.Path)
	if err != nil {
		return plugin.Analysis{}, err
	}
	a := plugin.Analysis{EnvID: env.ID, At: profile.ScannedAt, Profile: profile, Recs: plugin.Match(profile, catalog)}
	for _, p := range catalog {
		if p.Installed {
			a.Installed = append(a.Installed, p)
		}
	}
	return a, s.store.SaveAnalysis(a)
}

// Inspect reads a plugin's components (never runs its code).
func (s *Service) Inspect(ctx context.Context, env environment.Environment, id string) (plugin.Inspection, error) {
	return s.mgr.Inspect(ctx, env.Path, id)
}

// Scopes, in the order the install dialog offers them (local is the default).
var Scopes = []string{ports.ScopeLocal, ports.ScopeProject, ports.ScopeUser}

// InstallCommand is the exact command shown for approval.
func (s *Service) InstallCommand(id, scope string) string {
	return strings.Join(s.mgr.InstallCommand(id, scope), " ")
}

// ScopeFile is the settings file an install at scope changes.
func (s *Service) ScopeFile(env environment.Environment, scope string) string {
	return s.mgr.ScopeFile(env.Path, scope)
}

// ErrNotApproved is returned when Install is called without approval.
var ErrNotApproved = errors.New("installing a plugin needs explicit approval")

// Approval records what the user approved in the install dialog.
type Approval struct {
	ID    string
	Scope string
	// SharedConfirmed is the second confirmation for project scope (it
	// changes a committed, shared settings file).
	SharedConfirmed bool
}

// Install installs an approved plugin and refreshes the analysis.
func (s *Service) Install(ctx context.Context, env environment.Environment, a Approval) (string, error) {
	switch {
	case a.ID == "":
		return "", ErrNotApproved
	case a.Scope == ports.ScopeProject && !a.SharedConfirmed:
		return "", fmt.Errorf("%w: project scope changes a shared, committed file and needs a second confirmation", ErrNotApproved)
	}
	out, err := s.mgr.Install(ctx, env.Path, a.ID, a.Scope)
	if err != nil {
		return out, err
	}
	if _, err := s.Analyze(ctx, env); err != nil {
		return out, nil // installed; the analysis refreshes next time
	}
	return out, nil
}
