// Package workflows is the workflow engine's application layer: it loads,
// merges and explains workflows, tracks per-task stage state in task.yaml,
// and turns prompts and artifact writes into stage transitions. It never
// runs work itself; the coding runtime does.
package workflows

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Service implements workflow use cases.
type Service struct {
	src      ports.WorkflowSource
	projects ports.EnvironmentStore
	tasks    ports.TaskStore
	now      func() time.Time
	user     string

	installer ports.WorkflowInstaller
	installMu sync.Mutex // one install at a time

	audits ports.AuditStore // audit records and audit.yaml parsing (ADR-0019)
	model  string           // the model new sessions are configured with, "" when unknown

	mu   sync.Mutex
	seen map[string]string // env/key/artifact → last seen sha
}

// New builds a Service. user is recorded as the approver.
func New(src ports.WorkflowSource, projects ports.EnvironmentStore, tasks ports.TaskStore, user string, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	if user == "" {
		user = "user"
	}
	return &Service{src: src, projects: projects, tasks: tasks, now: now, user: user, seen: map[string]string{}}
}

// Summary describes a workflow available in an environment.
type Summary struct {
	ID         string
	Name       string
	Source     workflow.Source // global, or local (override or purely local)
	Extends    string
	Default    bool
	Overridden bool // a local override shadows the global workflow
	Custom     bool // the developer's own workflow (carries the custom marker)
	// BuiltinClash is set for a custom workflow whose id is also a built-in
	// of this release; the custom one takes precedence.
	BuiltinClash bool
	// Notice is a line the UI shows under the row; today it says that a home
	// or repo folder with a protected id is being ignored.
	Notice string
	// OverridePath is the repo's workflow.yaml for this id, set when the repo
	// defines it (an override or a repo-only workflow).
	OverridePath string
	Err          error
	// Audit is the latest audit of this workflow, nil when it was never
	// audited (or the record is unreadable).
	Audit *AuditStatus
}

// Editable reports whether the workflow creator can edit this workflow:
// only a custom workflow installed globally and not overridden in the
// repository. When it can't, why says so, for the developer.
func (s Summary) Editable() (ok bool, why string) {
	switch {
	case s.Source == workflow.Protected:
		return false, s.ID + " is a protected built-in: it can't be edited"
	case s.Source == workflow.Local && !s.Overridden:
		return false, s.ID + " is defined in this repository: only custom workflows can be edited (press n to create one)"
	case s.Overridden:
		return false, s.ID + " is overridden in this repository: the repository copy wins, so editing the global one would not change what runs here"
	case !s.Custom:
		return false, s.ID + " is a built-in: it can't be edited (press n to create a new workflow)"
	}
	return true, ""
}

// List returns the environment's effective workflows: global ones, shadowed
// by local workflows/overrides with the same id.
func (s *Service) List(ctx context.Context, env environment.Environment) ([]Summary, error) {
	globals, err := s.src.ListGlobalWorkflows()
	if err != nil {
		return nil, err
	}
	locals, err := s.src.ListLocalWorkflows(env.Path)
	if err != nil {
		return nil, err
	}
	def := ""
	if p, err := s.projects.LoadProject(env.Path); err == nil {
		def = p.DefaultWorkflow
	}
	custom := map[string]ports.CustomWorkflow{}
	if cws, err := s.src.CustomWorkflows(); err == nil { // best effort: never fails the list
		for _, c := range cws {
			custom[c.ID] = c
		}
	}
	// A repo folder with a protected id is ignored (reported via Notice).
	locals = slices.DeleteFunc(slices.Clone(locals), workflow.IsProtected)
	shadow := map[string]string{}
	if sh, err := s.src.ShadowedProtected(env.Path); err == nil { // best effort: never fails the list
		for _, w := range sh {
			shadow[w.ID] = shadowNotice(w)
		}
	}
	ids := append(append([]string{}, globals...), locals...)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	var out []Summary
	for _, id := range ids {
		e, err := s.Resolve(ctx, env, id)
		sum := Summary{ID: id, Name: e.Name, Source: e.Source, Extends: e.Extends, Default: id == def, Err: err, Notice: shadow[id],
			Overridden: slices.Contains(locals, id) && slices.Contains(globals, id)}
		if slices.Contains(locals, id) {
			sum.OverridePath = s.src.LocalWorkflowPath(env.Path, id)
		}
		// The marker only exists on global folders; a repo-only workflow is never custom.
		if c, ok := custom[id]; ok && slices.Contains(globals, id) && !workflow.IsProtected(id) {
			sum.Custom, sum.BuiltinClash = true, c.BuiltinClash
		}
		if sum.Source == "" && workflow.IsProtected(id) {
			sum.Source = workflow.Protected // its load failed; it is still the protected row
		}
		if sum.Source == "" {
			sum.Source = workflow.Global
			if slices.Contains(locals, id) {
				sum.Source = workflow.Local
			}
		}
		sum.Audit = s.auditStatus(sum)
		out = append(out, sum)
	}
	return out, nil
}

// shadowNotice says which folders with a protected id are being ignored.
func shadowNotice(w ports.ShadowedWorkflow) string {
	var where []string
	if w.Home {
		where = append(where, "your home workflows")
	}
	if w.Repo {
		where = append(where, "this repository's workflows")
	}
	return "protected workflow: ignoring the folder with this id in " + strings.Join(where, " and ")
}

// Resolve returns the effective workflow id for env (merged, validated, hashed).
// A protected id resolves to the protected workflow before any repo or home
// folder is consulted, and nothing may extend it (ADR-0016).
func (s *Service) Resolve(ctx context.Context, env environment.Environment, id string) (workflow.Effective, error) {
	if workflow.IsProtected(id) {
		base, err := s.src.LoadGlobalWorkflow(id)
		if err != nil {
			return workflow.Effective{}, fmt.Errorf("protected workflow %s: %w", id, err)
		}
		return workflow.Resolve(base, nil)
	}
	locals, err := s.src.ListLocalWorkflows(env.Path)
	if err != nil {
		return workflow.Effective{}, err
	}
	var local *workflow.Loaded
	if slices.Contains(locals, id) {
		if local, err = s.src.LoadLocalWorkflow(env.Path, id); err != nil {
			return workflow.Effective{}, fmt.Errorf("local workflow %s: %w", id, err)
		}
	}
	baseID := id
	if local != nil && local.Def.Extends != "" {
		baseID = strings.TrimPrefix(local.Def.Extends, "global:")
		if workflow.IsProtected(baseID) {
			return workflow.Effective{}, fmt.Errorf("local workflow %s: extends %s: %w", id, baseID, workflow.ProtectedError(baseID))
		}
	}
	var base *workflow.Loaded
	if local == nil || local.Def.Extends != "" {
		if base, err = s.src.LoadGlobalWorkflow(baseID); err != nil {
			return workflow.Effective{}, fmt.Errorf("global workflow %s: %w", baseID, err)
		}
	}
	return workflow.Resolve(base, local)
}

// Default returns the environment's default workflow (project.yaml).
func (s *Service) Default(ctx context.Context, env environment.Environment) (workflow.Effective, error) {
	p, err := s.projects.LoadProject(env.Path)
	if err != nil {
		return workflow.Effective{}, err
	}
	id := p.DefaultWorkflow
	if id == "" {
		id = "software-development"
	}
	return s.Resolve(ctx, env, id)
}

// ScaffoldOverride creates a repository override of a global workflow.
func (s *Service) ScaffoldOverride(ctx context.Context, env environment.Environment, id string) (string, error) {
	if workflow.IsProtected(id) {
		return "", workflow.ProtectedError(id)
	}
	return s.src.ScaffoldOverride(env.Path, id)
}

// TaskView is a task with its effective workflow.
type TaskView struct {
	Task     task.Task
	Workflow workflow.Effective
	State    workflow.TaskState
	Changed  bool  // the effective workflow changed since the task adopted it
	Err      error // the workflow doesn't resolve
	// Evidence lists the requests in evidence.md (open ones wait for the developer).
	Evidence []workflow.EvidenceRequest
}

// ArchiveNudge is the non-blocking reminder shown when the task's spec was
// approved but the living specs weren't updated (ADR-0015). atFinish selects
// the finish-dialog rule (see workflow.ArchiveNudge).
func (v TaskView) ArchiveNudge(atFinish bool) (string, bool) {
	if v.Err != nil {
		return "", false
	}
	return workflow.ArchiveNudge(v.Workflow, v.State, atFinish)
}

// ForTask returns the task's workflow, initializing task.yaml's workflow
// section on first use. It never adopts a changed workflow silently.
func (s *Service) ForTask(ctx context.Context, env environment.Environment, key string) (TaskView, error) {
	t, err := s.tasks.GetTask(env.Path, key)
	if err != nil {
		return TaskView{}, err
	}
	id := ""
	if t.Workflow != nil {
		id = t.Workflow.ID
	}
	if id == "" {
		id = s.ForType(ctx, env, t.IssueType)
	}
	e, err := s.Resolve(ctx, env, id)
	if err != nil {
		return TaskView{Task: t, Err: err}, nil
	}
	if t.Workflow == nil {
		st := workflow.NewTaskState(e)
		t.Workflow = &st
		if err := s.tasks.SaveTask(env.Path, t); err != nil {
			return TaskView{}, err
		}
	}
	v := TaskView{Task: t, Workflow: e, State: *t.Workflow, Changed: t.Workflow.ResolvedHash != e.Hash}
	if b, err := s.tasks.ReadArtifact(env.Path, key, workflow.EvidenceFile); err == nil {
		v.Evidence = workflow.ParseEvidence(string(b))
	}
	return v, nil
}

// Effective is ForTask's workflow (for launching sessions).
func (s *Service) Effective(ctx context.Context, env environment.Environment, key string) (*workflow.Effective, error) {
	v, err := s.ForTask(ctx, env, key)
	if err != nil {
		return nil, err
	}
	if v.Err != nil {
		return nil, v.Err
	}
	return &v.Workflow, nil
}

// BuiltinUpdates lists built-in folders (workflows and _protocols) that
// differ from this release.
func (s *Service) BuiltinUpdates(ctx context.Context) ([]ports.BuiltinStatus, error) {
	all, err := s.src.BuiltinStatus()
	if err != nil {
		return nil, err
	}
	var out []ports.BuiltinStatus
	for _, b := range all {
		if b.State != ports.BuiltinCurrent {
			out = append(out, b)
		}
	}
	return out, nil
}

// UpdateBuiltin replaces a built-in folder with this release's version
// (the old one is backed up). Tasks using it then show "workflow changed".
func (s *Service) UpdateBuiltin(ctx context.Context, id string) (string, error) {
	// Installs and updates change the same folders: one at a time.
	s.installMu.Lock()
	defer s.installMu.Unlock()
	return s.src.UpdateBuiltin(id)
}

// ForType returns the workflow id for a tracker issue type: project.yaml
// workflows_by_type, then the built-in defaults (Bug → bug-fix, Spike →
// technical-investigation), then default_workflow. An id that doesn't
// resolve falls back to the default workflow.
func (s *Service) ForType(ctx context.Context, env environment.Environment, issueType string) string {
	p, err := s.projects.LoadProject(env.Path)
	if err != nil {
		return "software-development"
	}
	id := p.WorkflowFor(ticket.KindOf(issueType).String())
	if _, err := s.Resolve(ctx, env, id); err != nil {
		return p.WorkflowFor("default")
	}
	return id
}

// Choice is the workflow suggested for a ticket in the start dialog.
type Choice struct {
	Suggested string   // from the issue type (or the task's current workflow)
	Options   []string // valid workflow ids
	Locked    bool     // the task already started a stage; switching isn't offered
}

// Suggest returns the workflow choice for starting key (issueType from the tracker).
func (s *Service) Suggest(ctx context.Context, env environment.Environment, key, issueType string) Choice {
	c := Choice{Suggested: s.ForType(ctx, env, issueType)}
	if list, err := s.List(ctx, env); err == nil {
		for _, w := range list {
			if w.Err == nil {
				c.Options = append(c.Options, w.ID)
			}
		}
	}
	if t, err := s.tasks.GetTask(env.Path, key); err == nil && t.Workflow != nil {
		c.Suggested = t.Workflow.ID
		c.Locked = started(*t.Workflow)
	}
	return c
}

func started(st workflow.TaskState) bool {
	for _, ss := range st.Stages {
		if ss != nil && ss.State != workflow.Pending {
			return true
		}
	}
	return false
}

// ErrWorkflowStarted is returned when switching a task that already started a stage.
var ErrWorkflowStarted = errors.New("the task already started a stage; adopt changes instead of switching")

// Select sets the task's workflow (only before any stage started).
func (s *Service) Select(ctx context.Context, env environment.Environment, key, id string) error {
	t, err := s.tasks.GetTask(env.Path, key)
	if err != nil {
		return err
	}
	if t.Workflow != nil && t.Workflow.ID == id {
		return nil
	}
	if t.Workflow != nil && started(*t.Workflow) {
		return ErrWorkflowStarted
	}
	e, err := s.Resolve(ctx, env, id)
	if err != nil {
		return err
	}
	st := workflow.NewTaskState(e)
	t.Workflow = &st
	if err := s.tasks.SaveTask(env.Path, t); err != nil {
		return err
	}
	s.record(env, key, task.ActWorkflowAdopted, "selected "+e.ID)
	return nil
}

// Waiting returns the open evidence requests per task key (tasks without
// any are omitted).
func (s *Service) Waiting(ctx context.Context, env environment.Environment, keys []string) map[string][]workflow.EvidenceRequest {
	out := map[string][]workflow.EvidenceRequest{}
	for _, k := range keys {
		b, err := s.tasks.ReadArtifact(env.Path, k, workflow.EvidenceFile)
		if err != nil {
			continue
		}
		if open := workflow.OpenEvidence(workflow.ParseEvidence(string(b))); len(open) > 0 {
			out[k] = open
		}
	}
	return out
}

// Adopt moves the task to the current effective workflow, carrying states.
func (s *Service) Adopt(ctx context.Context, env environment.Environment, key string) error {
	return s.update(ctx, env, key, task.ActWorkflowAdopted, func(v TaskView, st *workflow.TaskState) (bool, error) {
		st.Adopt(v.Workflow)
		return true, nil
	})
}

// update loads the task's state, applies fn, saves when fn reports a
// change, and records each stage transition in the task's activity log
// (as kind; "" = a plain stage transition).
func (s *Service) update(ctx context.Context, env environment.Environment, key string, kind task.ActivityKind, fn func(TaskView, *workflow.TaskState) (bool, error)) error {
	v, err := s.ForTask(ctx, env, key)
	if err != nil {
		return err
	}
	if v.Err != nil {
		return v.Err
	}
	before := map[string]workflow.StageStatus{}
	for id, ss := range v.State.Stages {
		if ss != nil {
			before[id] = *ss
		}
	}
	st := v.State.Clone()
	changed, err := fn(v, &st)
	if err != nil || !changed {
		return err
	}
	v.Task.Workflow = &st
	if err := s.tasks.SaveTask(env.Path, v.Task); err != nil {
		return err
	}
	s.recordTransitions(env, key, kind, v.Workflow, before, st)
	return nil
}

func (s *Service) recordTransitions(env environment.Environment, key string, kind task.ActivityKind, e workflow.Effective, before map[string]workflow.StageStatus, after workflow.TaskState) {
	if kind == task.ActWorkflowAdopted {
		s.record(env, key, kind, e.ID+" "+e.Hash)
		return
	}
	if kind == "" {
		kind = task.ActStageChanged
	}
	for _, stage := range e.Stages {
		old, now := before[stage.ID], after.State(stage.ID)
		if old.State == "" {
			old.State = workflow.Pending
		}
		if old.State == now.State && old.Stale == now.Stale {
			continue
		}
		detail := fmt.Sprintf("%s: %s → %s", stage.Name, old.State, now.State)
		if now.Stale && !old.Stale {
			detail = stage.Name + ": artifact changed after approval"
		}
		if kind == task.ActApproved && now.Approval != nil {
			detail += " (by " + now.Approval.By + ")"
		}
		s.record(env, key, kind, detail)
	}
}

func (s *Service) record(env environment.Environment, key string, kind task.ActivityKind, detail string) {
	_ = s.tasks.AppendActivity(env.Path, key, task.ActivityEntry{At: s.now().UTC(), Kind: kind, Detail: detail})
}

// OnPrompt marks the stage behind a "/grimoire:<skill>" prompt in-progress.
func (s *Service) OnPrompt(ctx context.Context, env environment.Environment, key, prompt string) (bool, error) {
	skill, ok := workflow.SkillFromPrompt(prompt)
	if !ok {
		return false, nil
	}
	changed := false
	err := s.update(ctx, env, key, "", func(v TaskView, st *workflow.TaskState) (bool, error) {
		if gate, ok := workflow.Gates(v.Workflow)[skill]; ok {
			if open, _ := gate.Check(*st); !open {
				return false, nil // the hook blocked it; nothing ran
			}
		}
		_, changed = st.OnSkillPrompt(v.Workflow, skill)
		return changed, nil
	})
	return changed, err
}

func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ScanArtifacts checks the task's output artifacts and applies any that
// appeared or changed since the last scan. Returns the stages that changed.
func (s *Service) ScanArtifacts(ctx context.Context, env environment.Environment, key string) ([]string, error) {
	var changed []string
	auditAwaiting := false
	err := s.update(ctx, env, key, "", func(v TaskView, st *workflow.TaskState) (bool, error) {
		defer func() {
			auditAwaiting = v.Workflow.ID == workflow.AuditorID && st.State(workflow.AuditAcceptStage).State == workflow.AwaitingApproval
		}()
		for _, stage := range v.Workflow.Stages {
			for _, out := range stage.Outputs {
				b, err := s.tasks.ReadArtifact(env.Path, key, out)
				if errors.Is(err, fs.ErrNotExist) {
					continue
				}
				if err != nil {
					return false, err
				}
				sha := digest(b)
				id := env.ID + "/" + key + "/" + out
				s.mu.Lock()
				prev := s.seen[id]
				s.seen[id] = sha
				s.mu.Unlock()
				if prev == sha {
					continue
				}
				changed = append(changed, st.OnArtifact(v.Workflow, out, sha)...)
			}
		}
		return len(changed) > 0, nil
	})
	if err == nil && auditAwaiting {
		// A re-score has no checkpoint and no approval: once its report is
		// written Grimoire stores it itself (the audit still needs its hash-free
		// checks to pass; otherwise the stage stays awaiting approval).
		if stored, _ := s.autoAcceptRescore(ctx, env, key); stored {
			changed = append(changed, workflow.AuditAcceptStage)
		}
	}
	return changed, err
}

// autoAcceptRescore approves the accept stage of a re-score audit task. It
// reports whether it stored the record; any problem leaves the stage awaiting
// approval (the Plan tab then shows the review with its problems).
func (s *Service) autoAcceptRescore(ctx context.Context, env environment.Environment, key string) (bool, error) {
	if s.audits == nil || s.installer == nil {
		return false, nil
	}
	req, err := s.auditRequest(env, key)
	if err != nil || req.Mode != workflow.AuditModeRescore {
		return false, nil
	}
	if _, err := s.ApproveStage(ctx, env, key, workflow.AuditAcceptStage, ApproveOptions{Auto: true}); err != nil {
		return false, err
	}
	return true, nil
}

// Approve approves a stage, recording the SHA-256 of its output artifact. The
// workflow creator's install stage can't be approved this way: it needs the
// draft hash the developer was shown (see ApproveStage).
func (s *Service) Approve(ctx context.Context, env environment.Environment, key, stageID string) error {
	_, err := s.ApproveStage(ctx, env, key, stageID, ApproveOptions{})
	return err
}

// ApproveResult is what ApproveStage reports besides the error.
type ApproveResult struct {
	// Notice is a line for the developer; the install summary for the
	// creator's install stage, empty otherwise.
	Notice string
	// OfferRescore is the id of a workflow whose edit the audit just
	// installed: the new version has no score yet, so the UI offers a re-score.
	OfferRescore string
}

// ApproveStage approves a stage like Approve and returns what the approval
// did. For a task of the workflow creator, approving its install stage
// installs the task's draft first (only the draft whose hash is
// opts.DraftHash, see ReviewDraft), and records the approval only when the
// install succeeded or had nothing to change.
func (s *Service) ApproveStage(ctx context.Context, env environment.Environment, key, stageID string, opts ApproveOptions) (ApproveResult, error) {
	var res ApproveResult
	err := s.update(ctx, env, key, task.ActApproved, func(v TaskView, st *workflow.TaskState) (bool, error) {
		stage, ok := v.Workflow.Stage(stageID)
		if !ok || len(stage.Outputs) == 0 {
			return false, fmt.Errorf("stage %s has no artifact to approve", stageID)
		}
		b, err := s.tasks.ReadArtifact(env.Path, key, stage.Outputs[0])
		if err != nil {
			return false, fmt.Errorf("read %s: %w", stage.Outputs[0], err)
		}
		sum := digest(b)
		if v.Workflow.ID == workflow.AuditorID && stageID == workflow.AuditAcceptStage {
			probe := st.Clone()
			if err := probe.Approve(v.Workflow, stageID, s.user, s.now(), sum); err != nil {
				return false, err
			}
			if res.Notice, res.OfferRescore, err = s.approveAudit(ctx, env, key, string(b), opts); err != nil {
				return false, err
			}
			return true, st.Approve(v.Workflow, stageID, s.user, s.now(), sum)
		}
		if v.Workflow.ID == workflow.CreatorID && stageID == workflow.CreatorInstallStage {
			// Check the approval is possible before installing anything.
			probe := st.Clone()
			if err := probe.Approve(v.Workflow, stageID, s.user, s.now(), sum); err != nil {
				return false, err
			}
			if res.Notice, err = s.installCreatorDraft(ctx, env, key, string(b), opts.DraftHash); err != nil {
				return false, err
			}
		}
		return true, st.Approve(v.Workflow, stageID, s.user, s.now(), sum)
	})
	return res, err
}

// Reject sends a stage back to in-progress and appends the note to
// feedback.md under "## <Stage> feedback".
func (s *Service) Reject(ctx context.Context, env environment.Environment, key, stageID, note string) error {
	return s.update(ctx, env, key, task.ActRejected, func(v TaskView, st *workflow.TaskState) (bool, error) {
		if err := st.Reject(v.Workflow, stageID); err != nil {
			return false, err
		}
		if strings.TrimSpace(note) != "" {
			stage, _ := v.Workflow.Stage(stageID)
			prev, _ := s.tasks.ReadArtifact(env.Path, key, "feedback.md")
			entry := fmt.Sprintf("\n## %s feedback (%s)\n\n%s\n", stage.Name, s.now().UTC().Format("2006-01-02 15:04"), strings.TrimSpace(note))
			if err := s.tasks.WriteArtifact(env.Path, key, "feedback.md", string(prev)+entry); err != nil {
				return false, err
			}
		}
		return true, nil
	})
}

// Skip skips an optional stage.
func (s *Service) Skip(ctx context.Context, env environment.Environment, key, stageID string) error {
	return s.update(ctx, env, key, task.ActSkipped, func(v TaskView, st *workflow.TaskState) (bool, error) {
		return true, st.Skip(v.Workflow, stageID)
	})
}

// Next returns the next unfinished stage and whether its dependencies are met.
func (s *Service) Next(ctx context.Context, env environment.Environment, key string) (workflow.Stage, bool, string, error) {
	v, err := s.ForTask(ctx, env, key)
	if err != nil {
		return workflow.Stage{}, false, "", err
	}
	if v.Err != nil {
		return workflow.Stage{}, false, "", v.Err
	}
	st, ready, why, ok := v.State.Next(v.Workflow)
	if !ok {
		return workflow.Stage{}, false, "all stages are finished", nil
	}
	return st, ready, why, nil
}

// Artifact reads a task artifact (for the Plan tab viewer).
func (s *Service) Artifact(ctx context.Context, env environment.Environment, key, name string) (string, error) {
	b, err := s.tasks.ReadArtifact(env.Path, key, name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return string(b), err
}
