// Package auditor starts sessions of the protected workflow auditor: it
// creates the ticketless task, selects the auditor workflow and stages the
// files the auditor relies on (docs/architecture/workflow-audit.md).
package auditor

import (
	"context"
	"fmt"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// TitlePrefix starts the title of audit tasks, so the Sessions list shows them
// as audits and not as tickets.
const TitlePrefix = "Audit workflow: "

// RescoreTitlePrefix starts the title of re-score tasks.
const RescoreTitlePrefix = "Re-score workflow: "

// Tasks creates the ticketless task (the tasks service).
type Tasks interface {
	CreateManual(ctx context.Context, env environment.Environment, title, description string) (task.Task, error)
}

// Workflows selects a task's workflow and reads the audit target (the
// workflows service).
type Workflows interface {
	Select(ctx context.Context, env environment.Environment, key, id string) error
	AuditTarget(ctx context.Context, env environment.Environment, id string) (workflow.AuditTarget, error)
}

// Files writes into a task folder (confined to it).
type Files interface {
	WriteArtifact(repo, key, name, content string) error
}

// Service starts audit tasks.
type Service struct {
	tasks     Tasks
	workflows Workflows
	files     Files
}

// New builds a Service.
func New(t Tasks, w Workflows, f Files) *Service {
	return &Service{tasks: t, workflows: w, files: f}
}

// Start creates an audit task for workflow id in env and stages its files.
// The session itself is opened by the caller. The target is checked before
// anything is created, so a workflow that vanished or can't be audited leaves
// nothing on disk.
func (s *Service) Start(ctx context.Context, env environment.Environment, id string) (task.Task, error) {
	return s.start(ctx, env, id, workflow.AuditModeAudit, TitlePrefix)
}

// Rescore creates a re-score task: an audit that only scores the installed
// workflow. It has no checkpoint and no approval; Grimoire stores the record
// when the report is written.
func (s *Service) Rescore(ctx context.Context, env environment.Environment, id string) (task.Task, error) {
	return s.start(ctx, env, id, workflow.AuditModeRescore, RescoreTitlePrefix)
}

func (s *Service) start(ctx context.Context, env environment.Environment, id, mode, titlePrefix string) (task.Task, error) {
	target, err := s.workflows.AuditTarget(ctx, env, id)
	if err != nil {
		return task.Task{}, err
	}
	req := workflow.AuditRequest{Kind: target.Kind, Workflow: target.ID, Base: target.Base, Mode: mode}
	hint, err := req.Render()
	if err != nil {
		return task.Task{}, err
	}
	t, err := s.tasks.CreateManual(ctx, env, titlePrefix+target.ID, "")
	if err != nil {
		return task.Task{}, err
	}
	if err := s.workflows.Select(ctx, env, t.Key, workflow.AuditorID); err != nil {
		return t, fmt.Errorf("select %s: %w", workflow.AuditorID, err)
	}
	if err := s.files.WriteArtifact(env.Path, t.Key, workflow.AuditRequestFile, hint); err != nil {
		return t, fmt.Errorf("write %s: %w", workflow.AuditRequestFile, err)
	}
	if err := s.writeReference(env.Path, t.Key, target); err != nil {
		return t, fmt.Errorf("write reference: %w", err)
	}
	return t, nil
}

func (s *Service) writeReference(repo, key string, t workflow.AuditTarget) error {
	for _, f := range t.Snapshot.Files {
		if err := s.files.WriteArtifact(repo, key, "reference/current/"+f.Path, string(f.Data)); err != nil {
			return err
		}
	}
	for _, p := range t.Protocols {
		if !workflow.ValidID(p.Name) {
			continue // a protocol name that can't be a file name is not staged
		}
		if err := s.files.WriteArtifact(repo, key, "reference/protocols/"+p.Name+".md", p.Text); err != nil {
			return err
		}
	}
	if t.Kind == workflow.AuditCustom {
		return s.files.WriteArtifact(repo, key, "reference/history/index.yaml", workflow.HistoryIndexYAML(t.Index))
	}
	return nil
}
