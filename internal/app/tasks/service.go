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
	"strings"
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
	// Branch is the effective branch of a new task (the requested override, else
	// the default). Empty when the task exists or project.yaml is invalid.
	Branch string
}

// PreflightRequest identifies the ticket to check. Branch is an optional
// override of the default branch name (new tasks only).
type PreflightRequest struct {
	Key, IssueType, Title, Branch string
	// Suggested is the tracker's branch name for the ticket (Linear's
	// branchName). When it is a valid name it replaces the generated default.
	Suggested string
}

// StartOptions tune StartFromTicket. Branch overrides the default branch name
// of a NEW task; an existing task keeps its stored branch.
type StartOptions struct {
	Branch string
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
func (s *Service) Preflight(ctx context.Context, env environment.Environment, req PreflightRequest) Preflight {
	key := req.Key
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
		c, branch := s.checkBranch(ctx, env, proj, req)
		add(c)
		if c.OK {
			pf.Branch = branch
		}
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

// CheckBranch validates the branch name req.Branch (empty = the default) for a
// new task of the given ticket. The TUI calls it after the user edits the name.
func (s *Service) CheckBranch(ctx context.Context, env environment.Environment, req PreflightRequest) Check {
	proj, err := s.d.Projects.LoadProject(env.Path)
	if err != nil {
		return Check{Name: "Branch", Detail: "project.yaml invalid", Fix: err.Error()}
	}
	c, _ := s.checkBranch(ctx, env, proj, req)
	return c
}

// defaultBranch is the branch a new task gets when the user doesn't override it:
// the tracker's suggested name when it has a valid one (branch_prefix is then not
// used), otherwise <prefix><key>-<title slug>.
func defaultBranch(proj environment.ProjectConfig, req PreflightRequest) string {
	if s := strings.TrimSpace(req.Suggested); s != "" && task.ValidBranchName(s) == nil {
		return s
	}
	return task.BranchName(prefixFor(proj, req.IssueType), req.Key, req.Title)
}

// checkBranch returns the "Branch" check and the effective branch name.
//
// An existing default-named branch is reused (today's behaviour). An override
// must be a valid name that doesn't exist yet: EnsureWorktree would silently
// check out an existing branch and Finish force-deletes the task's branch, so
// adopting a foreign branch by typo is dangerous.
//
// Nested names (`feat` vs `feat/x`) are not detected here; git refuses them in
// `worktree add`, which runs before CreateTask, so no half-made task is left.
func (s *Service) checkBranch(ctx context.Context, env environment.Environment, proj environment.ProjectConfig, req PreflightRequest) (Check, string) {
	def := defaultBranch(proj, req)
	name := strings.TrimSpace(req.Branch)
	if name == "" {
		name = def
	}
	fail := func(detail, fix string) (Check, string) {
		return Check{Name: "Branch", Detail: detail, Fix: fix}, name
	}
	if err := task.ValidBranchName(name); err != nil {
		return fail(name, err.Error())
	}
	if err := s.d.Git.ValidBranch(ctx, env.Path, name); err != nil {
		return fail(name, err.Error())
	}
	exists, err := s.d.Git.BranchExists(ctx, env.Path, name)
	if err != nil {
		return fail(name, "Can't check the branch: "+err.Error())
	}
	switch {
	case exists && name != def:
		return fail(name, "Branch "+name+" already exists; pick another name")
	case exists:
		return Check{Name: "Branch", OK: true, Detail: "existing branch " + name}, name
	}
	return Check{Name: "Branch", OK: true, Detail: "new branch " + name}, name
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
//
// opts.Branch overrides the default branch of a new task (trimmed; empty or
// equal to the default means no override). It is re-validated here because a
// branch may have appeared since the preflight.
func (s *Service) StartFromTicket(ctx context.Context, env environment.Environment, t ticket.Ticket, opts StartOptions) (task.Task, error) {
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
	branch := defaultBranch(proj, PreflightRequest{Key: t.Key, IssueType: t.Type, Title: t.Title, Suggested: t.Branch})
	if o := strings.TrimSpace(opts.Branch); o != "" && o != branch {
		req := PreflightRequest{Key: t.Key, IssueType: t.Type, Title: t.Title, Branch: o, Suggested: t.Branch}
		if c, _ := s.checkBranch(ctx, env, proj, req); !c.OK {
			return task.Task{}, fmt.Errorf("branch %s: %s", c.Detail, c.Fix)
		}
		branch = o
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
			Branch: branch,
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
	}, StartOptions{}) // manual tasks always use the default branch name
}

// List returns the environment's tasks, newest first.
func (s *Service) List(ctx context.Context, env environment.Environment) ([]task.Task, error) {
	return s.d.Tasks.ListTasks(env.Path)
}
