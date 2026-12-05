// Package tasks implements the ticket-to-task use cases: preflight checks,
// starting work on a ticket (task folder, ticket.md, worktree + branch), and
// manual LOCAL-n tasks.
package tasks

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// LiveChecker reports a task's live session (the session manager).
type LiveChecker interface {
	LiveFor(envID, key string) (string, bool)
}

// Deps are the ports the service uses.
type Deps struct {
	Git       ports.Git
	Worktrees ports.Worktrees
	Changes   ports.Changes
	CodeHost  ports.CodeHost // nil = no pull request status
	Projects  ports.EnvironmentStore
	Tasks     ports.TaskStore
	Sessions  ports.SessionStore
	Runtime   ports.Runtime
	Live      LiveChecker
	Now       func() time.Time
}

// Service implements task use cases.
type Service struct {
	d            Deps
	worktreeRoot string
}

// New builds a Service. worktreeRoot is absolute.
func New(d Deps, worktreeRoot string) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d, worktreeRoot: worktreeRoot}
}

// Check is one preflight line.
type Check struct {
	Name   string
	OK     bool
	Detail string
	Fix    string // how to fix it when !OK
}

// Preflight is the result of checking a ticket before starting work (J2 step 5).
type Preflight struct {
	Key         string
	Checks      []Check
	Existing    *task.Task // the task already exists
	HasSessions bool       // it has previous sessions (resume possible)
	LiveSession string     // a live session id, if any
}

// OK reports whether every check passed.
func (p Preflight) OK() bool {
	for _, c := range p.Checks {
		if !c.OK {
			return false
		}
	}
	return true
}

// Preflight checks that work on key can start in env.
func (s *Service) Preflight(ctx context.Context, env environment.Environment, key, issueType, title string) Preflight {
	pf := Preflight{Key: key}
	add := func(c Check) { pf.Checks = append(pf.Checks, c) }

	if !task.ValidKey(key) {
		add(Check{Name: "Ticket key", Detail: key, Fix: "Ticket keys must look like ABC-123"})
		return pf
	}
	info, err := s.d.Git.RepoInfo(ctx, env.Path)
	switch {
	case err != nil:
		add(Check{Name: "Repository", Detail: env.Path, Fix: "The repository is missing or not a git repo: " + err.Error()})
	case info.MainCheckout != env.Path:
		add(Check{Name: "Repository", Detail: env.Path, Fix: "Registered path is not the main checkout (" + info.MainCheckout + ")"})
	default:
		add(Check{Name: "Repository", OK: true, Detail: env.Path})
	}
	proj, projErr := s.d.Projects.LoadProject(env.Path)
	if projErr != nil {
		add(Check{Name: "project.yaml", Detail: "invalid", Fix: projErr.Error()})
	} else {
		add(Check{Name: "project.yaml", OK: true, Detail: "valid"})
	}
	if rt, err := s.d.Runtime.Detect(ctx); err != nil {
		add(Check{Name: s.d.Runtime.Name(), Detail: "not found", Fix: "Install it or set runtime." + s.d.Runtime.Name() + ".binary in settings.yaml"})
	} else if !rt.Supported {
		add(Check{Name: s.d.Runtime.Name(), Detail: rt.Version, Fix: "Update to " + rt.MinVersion + " or newer"})
	} else {
		add(Check{Name: s.d.Runtime.Name(), OK: true, Detail: rt.Version})
	}

	if t, err := s.d.Tasks.GetTask(env.Path, key); err == nil {
		pf.Existing = &t
		if _, err := os.Stat(t.Worktree.Path); err == nil {
			add(Check{Name: "Worktree", OK: true, Detail: "reuse " + t.Worktree.Branch})
		} else {
			add(Check{Name: "Worktree", OK: true, Detail: "recreate " + t.Worktree.Branch})
		}
		if ss, err := s.d.Sessions.ListSessions(env.Path, key); err == nil && len(ss) > 0 {
			pf.HasSessions = true
		}
	} else if projErr == nil {
		branch := task.BranchName(prefixFor(proj, issueType), key, title)
		add(Check{Name: "Worktree", OK: true, Detail: "new branch " + branch})
	}
	if s.d.Live != nil {
		if id, ok := s.d.Live.LiveFor(env.ID, key); ok {
			pf.LiveSession = id
			add(Check{Name: "Session", OK: true, Detail: "already running (will attach)"})
		} else {
			add(Check{Name: "Session", OK: true, Detail: "no live session"})
		}
	}
	return pf
}

func prefixFor(p environment.ProjectConfig, issueType string) string {
	kind := ""
	switch ticket.KindOf(issueType) {
	case ticket.KindFeature:
		kind = "feature"
	case ticket.KindBug:
		kind = "bug"
	}
	return p.Worktrees.BranchPrefix.PrefixFor(kind)
}

// StartFromTicket returns the task for t, creating it (task.yaml, ticket.md,
// worktree + branch named from the issue type) if it doesn't exist yet. An
// existing task gets its worktree recreated if it was removed.
func (s *Service) StartFromTicket(ctx context.Context, env environment.Environment, t ticket.Ticket) (task.Task, error) {
	if !task.ValidKey(t.Key) {
		return task.Task{}, task.ErrInvalidKey{Key: t.Key}
	}
	if existing, err := s.d.Tasks.GetTask(env.Path, t.Key); err == nil {
		if _, err := s.ensureWorktree(ctx, env, existing); err != nil {
			return task.Task{}, err
		}
		return existing, nil
	}
	proj, err := s.d.Projects.LoadProject(env.Path)
	if err != nil {
		return task.Task{}, fmt.Errorf("project.yaml: %w", err)
	}
	source := t.Source
	if t.Source != ticket.SourceManual && proj.Tickets.Source != "" {
		source = proj.Tickets.Source
	}
	nt := task.Task{
		Version:   task.Version,
		Key:       t.Key,
		Source:    source,
		Title:     t.Title,
		IssueType: t.Type,
		Status:    task.Active,
		CreatedAt: s.d.Now().UTC().Truncate(time.Second),
		Worktree: task.Worktree{
			Path:   filepath.Join(s.worktreeRoot, env.ID, t.Key),
			Branch: task.BranchName(prefixFor(proj, t.Type), t.Key, t.Title),
			Base:   proj.Worktrees.Base,
		},
	}
	created, err := s.ensureWorktree(ctx, env, nt)
	if err != nil {
		return task.Task{}, err
	}
	if created && len(proj.Worktrees.Copy) > 0 {
		if _, err := s.d.Tasks.CopyIntoWorktree(env.Path, nt.Worktree.Path, proj.Worktrees.Copy); err != nil {
			return task.Task{}, fmt.Errorf("copy into worktree: %w", err)
		}
	}
	if err := s.d.Tasks.CreateTask(env.Path, nt); err != nil {
		return task.Task{}, err
	}
	if err := s.d.Tasks.WriteArtifact(env.Path, nt.Key, "ticket.md", t.Markdown(s.d.Now())); err != nil {
		return task.Task{}, err
	}
	s.record(env, nt.Key, task.ActTaskCreated, nt.Worktree.Branch)
	return nt, nil
}

func (s *Service) ensureWorktree(ctx context.Context, env environment.Environment, t task.Task) (bool, error) {
	created, err := s.d.Worktrees.EnsureWorktree(ctx, ports.WorktreeRequest{
		Repo: env.Path, Path: t.Worktree.Path, Branch: t.Worktree.Branch, Base: t.Worktree.Base,
	})
	if err != nil {
		return false, fmt.Errorf("worktree: %w", err)
	}
	return created, nil
}

// NextManualKey returns the next free LOCAL-<n> key in env.
func (s *Service) NextManualKey(env environment.Environment) (string, error) {
	tasks, err := s.d.Tasks.ListTasks(env.Path)
	if err != nil {
		return "", err
	}
	keys := make([]string, len(tasks))
	for i, t := range tasks {
		keys[i] = t.Key
	}
	return task.NextLocalKey(keys), nil
}

// CreateManual creates a LOCAL-n task without a tracker (offline/testing).
func (s *Service) CreateManual(ctx context.Context, env environment.Environment, title, description string) (task.Task, error) {
	if title == "" {
		return task.Task{}, errors.New("a manual task needs a title")
	}
	key, err := s.NextManualKey(env)
	if err != nil {
		return task.Task{}, err
	}
	return s.StartFromTicket(ctx, env, ticket.Ticket{
		Key: key, Title: title, Description: description, Source: ticket.SourceManual, Type: "Task",
	})
}

// List returns the environment's tasks, newest first.
func (s *Service) List(ctx context.Context, env environment.Environment) ([]task.Task, error) {
	return s.d.Tasks.ListTasks(env.Path)
}
