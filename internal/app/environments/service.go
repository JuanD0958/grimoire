// Package environments implements the environment use cases: register, list,
// detect-from-cwd, and last-used selection.
package environments

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// ExcludePattern is the line added to .git/info/exclude (after approval).
const ExcludePattern = ".grimoire/"

// ErrNotARepo is returned when a path isn't inside a git repository.
var ErrNotARepo = errors.New("not a git repository")

// Service implements environment use cases.
type Service struct {
	git          ports.Git
	store        ports.EnvironmentStore
	worktreeRoot string
	now          func() time.Time
}

// New builds a Service. worktreeRoot must be absolute (already ~-expanded).
func New(git ports.Git, store ports.EnvironmentStore, worktreeRoot string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{git: git, store: store, worktreeRoot: worktreeRoot, now: now}
}

// List returns all registered environments.
func (s *Service) List(ctx context.Context) ([]environment.Environment, error) {
	reg, err := s.store.LoadRegistry()
	if err != nil {
		return nil, err
	}
	return reg.Environments, nil
}

// Source says how an environment was selected.
type Source string

// Selection sources.
const (
	SourceNone     Source = ""
	SourceCwd      Source = "cwd"
	SourceLastUsed Source = "last-used"
)

// Resolution is the environment selected at startup.
type Resolution struct {
	Env    environment.Environment
	Source Source
}

// Found reports whether an environment was selected.
func (r Resolution) Found() bool { return r.Source != SourceNone }

// Resolve selects the environment for cwd: the one containing cwd (main
// checkout or task worktree), else the last-used one. A cwd match also becomes
// the new last-used environment.
func (s *Service) Resolve(ctx context.Context, cwd string) (Resolution, error) {
	reg, err := s.store.LoadRegistry()
	if err != nil {
		return Resolution{}, err
	}
	env, ok := reg.Detect(cwd, s.worktreeRoot)
	if !ok {
		// cwd may be in a worktree created outside worktree_root.
		if info, gerr := s.git.RepoInfo(ctx, cwd); gerr == nil {
			env, ok = reg.ByPath(info.MainCheckout)
		}
	}
	if ok {
		if reg.LastUsed != env.ID {
			_ = reg.SetLastUsed(env.ID)
			if err := s.store.SaveRegistry(reg); err != nil {
				return Resolution{}, err
			}
		}
		return Resolution{Env: env, Source: SourceCwd}, nil
	}
	if env, ok := reg.Get(reg.LastUsed); ok {
		return Resolution{Env: env, Source: SourceLastUsed}, nil
	}
	return Resolution{}, nil
}

// RegisterPlan describes what registering a repo will do, so the UI can show
// it and ask for approval before anything is written.
type RegisterPlan struct {
	Path          string // main checkout (absolute)
	ID            string
	Name          string
	DefaultBranch string
	// ExcludeFile is the .git/info/exclude path; NeedsExclude is true when it
	// doesn't already contain ExcludePattern.
	ExcludeFile   string
	NeedsExclude  bool
	ProjectExists bool // <repo>/.grimoire/project.yaml already present (kept as is)
}

// PlanRegister validates path and returns the registration plan. It rejects
// non-repos and already-registered repos. Nothing is written.
func (s *Service) PlanRegister(ctx context.Context, path string) (RegisterPlan, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return RegisterPlan{}, err
	}
	info, err := s.git.RepoInfo(ctx, abs)
	if err != nil {
		return RegisterPlan{}, fmt.Errorf("%s: %w", abs, ErrNotARepo)
	}
	reg, err := s.store.LoadRegistry()
	if err != nil {
		return RegisterPlan{}, err
	}
	if existing, ok := reg.ByPath(info.MainCheckout); ok {
		return RegisterPlan{}, fmt.Errorf("%s is %w as %q", info.MainCheckout, environment.ErrAlreadyRegistered, existing.ID)
	}
	base := filepath.Base(info.MainCheckout)
	plan := RegisterPlan{
		Path: info.MainCheckout,
		ID:   reg.UniqueID(environment.Slug(base)),
		Name: base,
	}
	if b, err := s.git.DefaultBranch(ctx, info.MainCheckout); err == nil {
		plan.DefaultBranch = b
	}
	if plan.ExcludeFile, err = s.git.InfoExcludePath(ctx, info.MainCheckout); err != nil {
		return RegisterPlan{}, err
	}
	has, err := s.git.InfoExcludeHas(ctx, info.MainCheckout, ExcludePattern)
	if err != nil {
		return RegisterPlan{}, err
	}
	plan.NeedsExclude = !has
	if plan.ProjectExists, err = s.store.ProjectExists(info.MainCheckout); err != nil {
		return RegisterPlan{}, err
	}
	return plan, nil
}

// Register executes plan. The info/exclude line is added only when
// approveExclude is true. The new environment becomes the last-used one.
func (s *Service) Register(ctx context.Context, plan RegisterPlan, approveExclude bool) (environment.Environment, error) {
	reg, err := s.store.LoadRegistry()
	if err != nil {
		return environment.Environment{}, err
	}
	env := environment.Environment{ID: plan.ID, Path: plan.Path, RegisteredAt: s.now().UTC().Truncate(time.Second)}
	if err := reg.Add(env); err != nil {
		return environment.Environment{}, err
	}
	if !plan.ProjectExists {
		if err := s.store.InitProject(plan.Path, environment.DefaultProject(plan.ID, plan.Name, plan.DefaultBranch)); err != nil {
			return environment.Environment{}, fmt.Errorf("create .grimoire: %w", err)
		}
	}
	if approveExclude && plan.NeedsExclude {
		if err := s.git.AddInfoExclude(ctx, plan.Path, ExcludePattern); err != nil {
			return environment.Environment{}, fmt.Errorf("update info/exclude: %w", err)
		}
	}
	_ = reg.SetLastUsed(env.ID)
	if err := s.store.SaveRegistry(reg); err != nil {
		return environment.Environment{}, err
	}
	return env, nil
}

// Select makes id the last-used environment.
func (s *Service) Select(ctx context.Context, id string) (environment.Environment, error) {
	reg, err := s.store.LoadRegistry()
	if err != nil {
		return environment.Environment{}, err
	}
	if err := reg.SetLastUsed(id); err != nil {
		return environment.Environment{}, err
	}
	env, _ := reg.Get(id)
	return env, s.store.SaveRegistry(reg)
}

// Branch returns the current branch of the environment's main checkout.
func (s *Service) Branch(ctx context.Context, env environment.Environment) (string, error) {
	return s.git.CurrentBranch(ctx, env.Path)
}
