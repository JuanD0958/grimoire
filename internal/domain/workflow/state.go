package workflow

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// StageState is a stage's progress within a task.
type StageState string

// Stage states (workflow-engine.md § Task stage state machine).
const (
	Pending          StageState = "pending"
	InProgress       StageState = "in-progress"
	AwaitingApproval StageState = "awaiting-approval"
	Approved         StageState = "approved"
	Done             StageState = "done"
	Skipped          StageState = "skipped"
)

// ApprovalRecord records who approved which artifact version.
type ApprovalRecord struct {
	By             string    `yaml:"by" json:"by"`
	At             time.Time `yaml:"at" json:"at"`
	ArtifactSHA256 string    `yaml:"artifact_sha256" json:"artifact_sha256"`
}

// StageStatus is one stage's state in task.yaml.
type StageStatus struct {
	State    StageState      `yaml:"state" json:"state"`
	Approval *ApprovalRecord `yaml:"approval,omitempty" json:"approval,omitempty"`
	Stale    bool            `yaml:"stale,omitempty" json:"stale,omitempty"` // approved artifact changed since
}

// TaskState is the workflow section of task.yaml.
type TaskState struct {
	ID           string                  `yaml:"id" json:"id"`
	ResolvedHash string                  `yaml:"resolved_hash" json:"resolved_hash"`
	Stages       map[string]*StageStatus `yaml:"stages" json:"stages"`
}

// NewTaskState starts every stage as pending.
func NewTaskState(e Effective) TaskState {
	st := TaskState{ID: e.ID, ResolvedHash: e.Hash, Stages: map[string]*StageStatus{}}
	for _, s := range e.Stages {
		st.Stages[s.ID] = &StageStatus{State: Pending}
	}
	return st
}

// Adopt moves a task to a changed effective workflow, carrying states over by
// stage id (new stages start pending, removed ones are dropped).
func (t *TaskState) Adopt(e Effective) {
	next := NewTaskState(e)
	for id, st := range t.Stages {
		if _, ok := next.Stages[id]; ok && st != nil {
			next.Stages[id] = st
		}
	}
	*t = next
}

func (t *TaskState) status(id string) *StageStatus {
	if t.Stages == nil {
		t.Stages = map[string]*StageStatus{}
	}
	st, ok := t.Stages[id]
	if !ok || st == nil {
		st = &StageStatus{State: Pending}
		t.Stages[id] = st
	}
	return st
}

// State returns a stage's state (pending if unknown).
func (t TaskState) State(id string) StageStatus {
	if st, ok := t.Stages[id]; ok && st != nil {
		return *st
	}
	return StageStatus{State: Pending}
}

// satisfied reports whether dependency d is met.
func (t TaskState) satisfied(d Dependency) bool {
	st := t.State(d.Stage)
	switch d.Requires {
	case RequiresApproved:
		return st.State == Approved && !st.Stale
	case RequiresPresent:
		return st.State != Pending
	default:
		return slices.Contains([]StageState{Done, Approved, Skipped}, st.State)
	}
}

// Readiness reports whether stage can run and, if not, why (for gating).
func (t TaskState) Readiness(e Effective, stageID string) (bool, string) {
	s, ok := e.Stage(stageID)
	if !ok {
		return false, fmt.Sprintf("unknown stage %q", stageID)
	}
	var missing []string
	for _, d := range s.DependsOn {
		if d.Requires == RequiresPresent {
			continue // soft dependency: never blocks
		}
		if !t.satisfied(d) {
			dep, _ := e.Stage(d.Stage)
			name := dep.Name
			if name == "" {
				name = d.Stage
			}
			switch {
			case d.Requires == RequiresApproved && t.State(d.Stage).Stale:
				missing = append(missing, name+" changed after approval; re-approve it")
			case d.Requires == RequiresApproved:
				missing = append(missing, name+" not approved yet")
			default:
				missing = append(missing, name+" not done yet")
			}
		}
	}
	if len(missing) > 0 {
		return false, strings.Join(missing, "; ")
	}
	return true, ""
}

// Next returns the first stage that isn't finished, and whether it's ready.
func (t TaskState) Next(e Effective) (Stage, bool, string, bool) {
	for _, s := range e.Stages {
		switch t.State(s.ID).State {
		case Done, Skipped:
			continue
		case Approved:
			if !t.State(s.ID).Stale {
				continue
			}
			return s, false, s.Name + " changed after approval: re-approve it (a) or reject it (r)", true
		case AwaitingApproval:
			return s, false, s.Name + " is awaiting approval: approve it (a) or reject it (r) in the Plan tab", true
		}
		ok, why := t.Readiness(e, s.ID)
		return s, ok, why, true
	}
	return Stage{}, false, "", false
}

// OnSkillPrompt marks the stage behind skill as in-progress (re-running a
// finished stage is allowed and resets its approval).
func (t *TaskState) OnSkillPrompt(e Effective, skill string) (string, bool) {
	s, ok := e.BySkill(skill)
	if !ok {
		return "", false
	}
	st := t.status(s.ID)
	if st.State == InProgress {
		return s.ID, false
	}
	*st = StageStatus{State: InProgress}
	return s.ID, true
}

// OnArtifact applies an output artifact being written (sha = its SHA-256):
// in-progress (or pending) stages producing it become done or
// awaiting-approval; an approved stage whose artifact changed becomes stale.
// It returns the ids of stages that changed.
func (t *TaskState) OnArtifact(e Effective, artifact, sha string) []string {
	var changed []string
	for _, s := range e.ByOutput(artifact) {
		st := t.status(s.ID)
		switch st.State {
		case Pending, InProgress:
			if s.Approval == ApprovalAfter {
				st.State = AwaitingApproval
			} else {
				st.State = Done
			}
			changed = append(changed, s.ID)
		case Approved:
			stale := st.Approval != nil && st.Approval.ArtifactSHA256 != sha
			if stale != st.Stale {
				st.Stale = stale
				changed = append(changed, s.ID)
			}
		}
	}
	return changed
}

// Approve approves a stage awaiting approval (or re-approves a stale one).
func (t *TaskState) Approve(e Effective, stageID, by string, at time.Time, sha string) error {
	s, ok := e.Stage(stageID)
	if !ok {
		return fmt.Errorf("unknown stage %q", stageID)
	}
	if s.Approval != ApprovalAfter {
		return fmt.Errorf("stage %s doesn't need approval", s.ID)
	}
	st := t.status(stageID)
	reapprove := st.State == Approved && st.Stale
	if st.State != AwaitingApproval && !reapprove {
		return fmt.Errorf("stage %s is %s, not awaiting approval", s.ID, st.State)
	}
	*st = StageStatus{State: Approved, Approval: &ApprovalRecord{By: by, At: at.UTC().Truncate(time.Second), ArtifactSHA256: sha}}
	return nil
}

// Reject sends a stage awaiting approval back to in-progress.
func (t *TaskState) Reject(e Effective, stageID string) error {
	st := t.status(stageID)
	if st.State != AwaitingApproval && st.State != Approved {
		return fmt.Errorf("stage %s is %s; only stages awaiting approval can be rejected", stageID, st.State)
	}
	*st = StageStatus{State: InProgress}
	return nil
}

// Skip skips an optional stage.
func (t *TaskState) Skip(e Effective, stageID string) error {
	s, ok := e.Stage(stageID)
	if !ok {
		return fmt.Errorf("unknown stage %q", stageID)
	}
	if !s.Optional {
		return fmt.Errorf("stage %s isn't optional", stageID)
	}
	*t.status(stageID) = StageStatus{State: Skipped}
	return nil
}

// Gate is the precomputed data the hook bridge needs to block a skill whose
// dependencies aren't met, without loading workflows (fast, offline).
type Gate struct {
	Stage    string            `json:"stage"`
	Name     string            `json:"name"`
	Requires []Dependency      `json:"requires"`
	Names    map[string]string `json:"names"`
}

// Gates returns skill → gate for every stage. Only approval dependencies
// (requires: approved) block a prompt; ordering dependencies are guidance
// that "run next stage" follows (workflow-engine.md § state machine).
func Gates(e Effective) map[string]Gate {
	out := map[string]Gate{}
	for _, s := range e.Stages {
		g := Gate{Stage: s.ID, Name: s.Name, Names: map[string]string{}}
		for _, d := range s.DependsOn {
			if d.Requires != RequiresApproved {
				continue
			}
			g.Requires = append(g.Requires, d)
			if dep, ok := e.Stage(d.Stage); ok {
				g.Names[d.Stage] = dep.Name
			}
		}
		out[s.Skill] = g
	}
	return out
}

// Check evaluates a gate against the task state; it returns a user-facing
// reason when the skill must be blocked.
func (g Gate) Check(t TaskState) (bool, string) {
	var missing []string
	for _, d := range g.Requires {
		if t.satisfied(d) {
			continue
		}
		name := g.Names[d.Stage]
		if name == "" {
			name = d.Stage
		}
		switch {
		case d.Requires == RequiresApproved && t.State(d.Stage).Stale:
			missing = append(missing, name+" changed after approval")
		case d.Requires == RequiresApproved:
			missing = append(missing, name+" not approved yet")
		default:
			missing = append(missing, name+" not done yet")
		}
	}
	if len(missing) == 0 {
		return true, ""
	}
	return false, strings.Join(missing, "; ") + ". Approve it in Grimoire → Plan tab (a), then run this again."
}

// SkillFromPrompt extracts <skill> from a "/grimoire:<skill> …" prompt.
func SkillFromPrompt(prompt string) (string, bool) {
	p := strings.TrimSpace(prompt)
	rest, ok := strings.CutPrefix(p, "/grimoire:")
	if !ok {
		return "", false
	}
	skill, _, _ := strings.Cut(rest, " ")
	skill = strings.TrimSpace(skill)
	return skill, skillPattern.MatchString(skill)
}

// Clone returns a deep copy (stage statuses are pointers).
func (t TaskState) Clone() TaskState {
	c := TaskState{ID: t.ID, ResolvedHash: t.ResolvedHash, Stages: make(map[string]*StageStatus, len(t.Stages))}
	for id, st := range t.Stages {
		if st == nil {
			continue
		}
		cp := *st
		if st.Approval != nil {
			a := *st.Approval
			cp.Approval = &a
		}
		c.Stages[id] = &cp
	}
	return c
}
