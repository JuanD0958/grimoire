// Package creator starts sessions of the protected workflow creator: it
// creates the ticketless task, selects the creator workflow and stages the
// files the creator relies on (docs/architecture/workflow-engine.md).
package creator

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Titles of creator tasks, so the Sessions list shows them as workflow
// creation and not as a ticket.
const (
	NewTitle      = "New workflow"
	EditTitlePref = "Edit workflow: "
)

// ErrNotEditable means the chosen workflow is not an installed custom one.
var ErrNotEditable = errors.New("only an installed custom workflow can be edited")

// ErrModeUnsupported means the mode can't be started from the tab yet.
var ErrModeUnsupported = errors.New("this mode can't be started yet")

// Tasks creates the ticketless task (the tasks service).
type Tasks interface {
	CreateManual(ctx context.Context, env environment.Environment, title, description string) (task.Task, error)
}

// Workflows selects a task's workflow (the workflows service).
type Workflows interface {
	Select(ctx context.Context, env environment.Environment, key, id string) error
}

// Installed reads installed custom workflows and their history.
type Installed interface {
	Installed(id string) (ports.InstalledWorkflow, error)
	HistoryVersion(id, dirName string) (workflow.Snapshot, error)
}

// Files writes into a task folder (confined to it).
type Files interface {
	WriteArtifact(repo, key, name, content string) error
}

// Service starts creator tasks.
type Service struct {
	tasks     Tasks
	workflows Workflows
	installed Installed
	files     Files
}

// New builds a Service.
func New(t Tasks, w Workflows, i Installed, f Files) *Service {
	return &Service{tasks: t, workflows: w, installed: i, files: f}
}

// Start creates a creator task for req in env and stages its files. The
// session itself is opened by the caller.
func (s *Service) Start(ctx context.Context, env environment.Environment, req workflow.CreatorRequest) (task.Task, error) {
	if err := req.Validate(); err != nil {
		return task.Task{}, err
	}
	title := NewTitle
	var ref *reference
	switch req.Mode {
	case workflow.CreatorCreate:
	case workflow.CreatorEdit:
		title = EditTitlePref + req.Workflow
		var err error
		if ref, err = s.readReference(req.Workflow); err != nil {
			return task.Task{}, err
		}
	default:
		return task.Task{}, fmt.Errorf("%w: %s", ErrModeUnsupported, req.Mode)
	}
	hint, err := req.Render()
	if err != nil {
		return task.Task{}, err
	}
	t, err := s.tasks.CreateManual(ctx, env, title, "")
	if err != nil {
		return task.Task{}, err
	}
	if err := s.workflows.Select(ctx, env, t.Key, workflow.CreatorID); err != nil {
		return t, fmt.Errorf("select %s: %w", workflow.CreatorID, err)
	}
	if err := s.files.WriteArtifact(env.Path, t.Key, workflow.CreatorRequestFile, hint); err != nil {
		return t, fmt.Errorf("write %s: %w", workflow.CreatorRequestFile, err)
	}
	if ref != nil {
		if err := ref.write(s.files, env.Path, t.Key); err != nil {
			return t, fmt.Errorf("write reference: %w", err)
		}
	}
	return t, nil
}

// reference is the read-only copy of an installed workflow and its history.
type reference struct {
	current  workflow.Snapshot
	index    []workflow.HistoryEntry
	previous map[string]workflow.Snapshot // by version folder
}

func (s *Service) readReference(id string) (*reference, error) {
	inst, err := s.installed.Installed(id)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", id, err)
	}
	if !inst.Exists || !inst.Custom {
		return nil, fmt.Errorf("%w: %s", ErrNotEditable, id)
	}
	r := &reference{current: inst.Snapshot, index: inst.Index, previous: map[string]workflow.Snapshot{}}
	for i, e := range inst.Index {
		if i == 0 { // the installed version is reference/current
			continue
		}
		snap, err := s.installed.HistoryVersion(id, e.Version)
		if err != nil {
			return nil, fmt.Errorf("read history %s %s: %w", id, e.Version, err)
		}
		r.previous[e.Version] = snap
	}
	return r, nil
}

func (r *reference) write(f Files, repo, key string) error {
	for _, file := range r.current.Files {
		if err := f.WriteArtifact(repo, key, "reference/current/"+file.Path, string(file.Data)); err != nil {
			return err
		}
	}
	for ver, snap := range r.previous {
		for _, file := range snap.Files {
			if err := f.WriteArtifact(repo, key, "reference/history/"+ver+"/"+file.Path, string(file.Data)); err != nil {
				return err
			}
		}
	}
	return f.WriteArtifact(repo, key, "reference/history/index.yaml", renderIndex(r.index))
}

// renderIndex writes the history index in the format of the installed one
// (newest first); an empty history is an empty list.
func renderIndex(entries []workflow.HistoryEntry) string {
	if len(entries) == 0 {
		return "versions: []\n"
	}
	var b strings.Builder
	b.WriteString("versions:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  - version: %s\n    date: %s\n    hash: %s\n    note: %s\n",
			strconv.Quote(e.Version), strconv.Quote(e.Date), strconv.Quote(e.Hash), strconv.Quote(e.Note))
	}
	return b.String()
}
