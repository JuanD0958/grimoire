package workflows

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Install and Restore implement ADR-0016's draft-then-install: Grimoire, not
// the agent, validates a draft and writes it into ~/.grimoire/workflows/.

// Install errors the caller (the approval screen) can tell apart.
var (
	// ErrNoInstaller means the service was built without an installer.
	ErrNoInstaller = errors.New("workflow install is not available")
	// ErrNotCustom means the target folder exists but is not a custom
	// workflow (no valid marker); install never overwrites it.
	ErrNotCustom = errors.New("the folder is not a custom workflow")
	// ErrHashMismatch means the content differs from the approved hash.
	ErrHashMismatch = errors.New("the content changed after it was approved")
	// ErrUnknownVersion means the version is not in the workflow's history.
	ErrUnknownVersion = errors.New("version not found in the history")
	// ErrNotBuiltin means a built-in copy was asked for an id that is not a
	// seeded built-in folder of this release.
	ErrNotBuiltin = errors.New("not a seeded built-in workflow")
	// ErrAlreadyCustom means the folder is already a custom workflow, so the
	// normal install applies, not the built-in copy.
	ErrAlreadyCustom = errors.New("the workflow is already custom")
	// ErrTamperedHistory means a stored version no longer matches its index entry.
	ErrTamperedHistory = errors.New("stored version does not match its history entry")
)

// DraftError carries every reason a draft was rejected.
type DraftError struct{ Issues []workflow.DraftIssue }

func (e *DraftError) Error() string {
	var parts []string
	for _, i := range e.Issues {
		parts = append(parts, i.String())
	}
	return "draft rejected: " + strings.Join(parts, "; ")
}

// LintError carries the findings of a failed lint; Findings has errors and
// warnings, in the linter's order.
type LintError struct{ Findings []workflow.Finding }

func (e *LintError) Error() string {
	n := 0
	for _, f := range e.Findings {
		if f.Severity == workflow.SeverityError {
			n++
		}
	}
	return fmt.Sprintf("workflow has %d lint error(s)", n)
}

// InstallRequest is the input of Install.
type InstallRequest struct {
	// DraftDir is the draft folder (usually inside the task folder).
	DraftDir string
	// ID is the target workflow id; the draft's workflow.yaml id must match.
	ID string
	// ExpectedHash is the content hash the developer approved; empty skips
	// the check (the caller owns approval).
	ExpectedHash string
	// Note is the one-line change note; empty records the default.
	Note string
}

// RestoreRequest is the input of Restore.
type RestoreRequest struct {
	ID      string
	Version string
	// ExpectedHash is the approved content hash of that version; optional.
	ExpectedHash string
}

// InFlightWarning says a task has progress in stages the new version no
// longer has.
type InFlightWarning struct {
	Env    string // repository path
	Task   string // task key
	Stages []string
}

// Message is the warning text.
func (w InFlightWarning) Message() string {
	stages := make([]string, len(w.Stages))
	for i, st := range w.Stages {
		stages[i] = workflow.SafeText(st)
	}
	return fmt.Sprintf("task %s (%s): stage %s may be removed or renamed by this version; its progress is lost if the task adopts it",
		workflow.SafeText(w.Task), workflow.SafeText(w.Env), strings.Join(stages, ", "))
}

// InstallResult is what Install and Restore return on success.
type InstallResult struct {
	ID      string
	Version string // the installed version (unchanged for a no-op)
	Hash    string // content hash
	NoOp    bool   // the content was already installed
	// Warnings are the linter's warnings.
	Warnings []workflow.Finding
	// InFlight are warnings for unfinished tasks that use removed stages.
	InFlight []InFlightWarning
	// Pruned lists the versions retention dropped from the history.
	Pruned []string
	// Notices are non-fatal problems: an incomplete task scan, or a pruned
	// folder that could not be removed.
	Notices []string
}

// WithInstaller sets the installer used by Install and Restore.
func (s *Service) WithInstaller(i ports.WorkflowInstaller) *Service {
	s.installer = i
	return s
}

// Install installs a draft as the custom workflow req.ID (see ADR-0016).
func (s *Service) Install(ctx context.Context, req InstallRequest) (InstallResult, error) {
	if s.installer == nil {
		return InstallResult{}, ErrNoInstaller
	}
	if err := workflow.CheckNewID(req.ID, nil); err != nil {
		return InstallResult{}, err
	}
	return s.installDraft(ctx, req, nil)
}

// draftCheck is a caller's rule on the draft's id, run on the same snapshot
// that is installed; exists says whether a workflow with that id is installed
// and same whether the draft is identical to it.
type draftCheck func(id string, exists, same bool) error

// installDraft reads the draft once and installs that snapshot. An empty
// req.ID means the id is the draft's own; check (optional) runs after the id
// is known and before anything is written.
func (s *Service) installDraft(ctx context.Context, req InstallRequest, check draftCheck) (InstallResult, error) {
	note, err := workflow.CheckNote(req.Note)
	if err != nil {
		return InstallResult{}, err
	}
	s.installMu.Lock()
	defer s.installMu.Unlock()
	snap, issues, err := s.installer.ReadDraft(req.DraftDir)
	if err != nil {
		return InstallResult{}, err
	}
	if len(issues) > 0 {
		return InstallResult{}, &DraftError{Issues: issues}
	}
	id := req.ID
	if id == "" {
		if id, _, issues = s.installer.DraftInfo(snap); len(issues) > 0 {
			return InstallResult{}, &DraftError{Issues: issues}
		}
		if err := workflow.CheckNewID(id, nil); err != nil {
			return InstallResult{}, err
		}
	}
	if check != nil {
		inst, err := s.installer.Installed(id)
		if err != nil {
			return InstallResult{}, err
		}
		same := inst.Exists && workflow.ContentHash(inst.Snapshot) == workflow.ContentHash(snap)
		if err := check(id, inst.Exists, same); err != nil {
			return InstallResult{}, err
		}
	}
	return s.installSnapshot(ctx, id, snap, note, req.ExpectedHash)
}

// Restore reinstalls a version from the history as a new version.
func (s *Service) Restore(ctx context.Context, req RestoreRequest) (InstallResult, error) {
	if s.installer == nil {
		return InstallResult{}, ErrNoInstaller
	}
	if err := workflow.CheckNewID(req.ID, nil); err != nil {
		return InstallResult{}, err
	}
	s.installMu.Lock()
	defer s.installMu.Unlock()
	inst, err := s.installer.Installed(req.ID)
	if err != nil {
		return InstallResult{}, err
	}
	if !inst.Exists {
		return InstallResult{}, fmt.Errorf("workflow %q is not installed", req.ID)
	}
	if !inst.Custom {
		return InstallResult{}, fmt.Errorf("%w: %s", ErrNotCustom, req.ID)
	}
	idx := slices.IndexFunc(inst.Index, func(e workflow.HistoryEntry) bool { return e.Version == req.Version })
	if idx < 0 {
		return InstallResult{}, fmt.Errorf("%w: %s %s", ErrUnknownVersion, req.ID, req.Version)
	}
	entry := inst.Index[idx]
	if idx == 0 { // the installed version: nothing to restore
		return s.installSnapshot(ctx, req.ID, inst.Snapshot, workflow.RestoreNote(req.Version), req.ExpectedHash)
	}
	snap, err := s.installer.HistoryVersion(req.ID, entry.Version) // entries store folder names
	if err != nil {
		return InstallResult{}, fmt.Errorf("%w: %s %s: %w", ErrUnknownVersion, req.ID, req.Version, err)
	}
	if workflow.ContentHash(snap) != entry.Hash {
		return InstallResult{}, fmt.Errorf("%w: %s", ErrTamperedHistory, req.Version)
	}
	return s.installSnapshot(ctx, req.ID, snap, workflow.RestoreNote(req.Version), req.ExpectedHash)
}

// installSnapshot is the shared pipeline: checks, lint, no-op detection,
// version and index, commit, then the in-flight scan.
func (s *Service) installSnapshot(ctx context.Context, id string, snap workflow.Snapshot, note, expected string) (InstallResult, error) {
	return s.installSnapshotAs(ctx, id, snap, note, expected, false)
}

// installSnapshotAs is installSnapshot with the option to turn a seeded
// built-in folder into a custom copy (fromBuiltin, ADR-0019): the id may then
// be a built-in's and the existing folder may be unmarked.
func (s *Service) installSnapshotAs(ctx context.Context, id string, snap workflow.Snapshot, note, expected string, fromBuiltin bool) (InstallResult, error) {
	draftID, newStages, issues := s.installer.DraftInfo(snap)
	if len(issues) > 0 {
		return InstallResult{}, &DraftError{Issues: issues}
	}
	if draftID != id {
		return InstallResult{}, fmt.Errorf("the draft's workflow.yaml id is %q but the target is %q", draftID, id)
	}
	inst, err := s.installer.Installed(id)
	if err != nil {
		return InstallResult{}, err
	}
	if fromBuiltin {
		if err := s.checkBuiltinCopy(id, inst); err != nil {
			return InstallResult{}, err
		}
	} else if inst.Exists && !inst.Custom {
		return InstallResult{}, fmt.Errorf("%w: %s (it has no custom marker; Grimoire won't overwrite it)", ErrNotCustom, id)
	}
	if !inst.Exists {
		builtins, err := s.installer.BuiltinIDs()
		if err != nil {
			return InstallResult{}, err
		}
		if err := workflow.CheckNewID(id, builtins); err != nil {
			return InstallResult{}, err
		}
	}
	hash := workflow.ContentHash(snap)
	if expected != "" && expected != hash {
		return InstallResult{}, fmt.Errorf("%w: approved %s, now %s", ErrHashMismatch, expected, hash)
	}
	instHash := ""
	if inst.Exists {
		instHash = workflow.ContentHash(inst.Snapshot)
	}
	now := s.now().UTC().Format(time.RFC3339)
	commit := ports.InstallCommit{ID: id}
	var entries []workflow.HistoryEntry
	if inst.Exists {
		prevDir := workflow.HistoryDirName(inst.Version, instHash)
		cur := workflow.HistoryEntry{Version: prevDir, Date: now, Hash: instHash, Note: "installed before history"}
		if fromBuiltin {
			cur.Note = "built-in version before the custom copy"
		}
		if inst.HasIndex && len(inst.Index) > 0 {
			// The index is the source of truth for history: the replaced
			// folder keeps the head entry's name (even if workflow_version was
			// edited by hand since), with its recorded date and note; only the
			// hash follows the folder's actual content.
			if head := inst.Index[0]; workflow.ValidHistoryDir(head.Version) {
				cur.Version = head.Version
			}
			cur.Date, cur.Note = inst.Index[0].Date, inst.Index[0].Note
			entries = append(entries, inst.Index[1:]...)
		}
		prevDir = cur.Version
		entries = append([]workflow.HistoryEntry{cur}, entries...)
		commit.PreviousDir = prevDir
	}
	var taken []string
	for _, e := range entries {
		taken = append(taken, e.Version)
	}
	// !inst.Exists is a new workflow. If .history/<id>/ was left behind by a
	// folder removed by hand, the next edit fails with an explicit error (the
	// later delete/rename work owns that cleanup).
	version := workflow.NextVersion(!inst.Exists, inst.Version, taken)
	wf, _ := snap.File(workflow.WorkflowFile)
	// The draft's own workflow_version is never trusted: lint and install
	// the content as it will be stamped.
	stamped := snap.With(workflow.WorkflowFile, workflow.StampVersion(wf, version))

	findings, err := s.installer.LintSnapshot(stamped)
	if err != nil {
		return InstallResult{}, err
	}
	findings = safeFindings(findings)
	res := InstallResult{ID: id, Hash: hash}
	for _, f := range findings {
		if f.Severity == workflow.SeverityError {
			return InstallResult{}, &LintError{Findings: findings}
		}
		res.Warnings = append(res.Warnings, f)
	}

	if inst.Exists && instHash == hash {
		res.NoOp, res.Version = true, inst.Version
		return res, nil
	}

	newEntry := workflow.HistoryEntry{Version: version, Date: now, Hash: hash, Note: note}
	kept, dropped := workflow.PlanRetention(append([]workflow.HistoryEntry{newEntry}, entries...))
	commit.Files, commit.Version, commit.Index, commit.FromBuiltin = stamped, version, kept, fromBuiltin
	for _, d := range dropped {
		commit.Prune = append(commit.Prune, d.Version)
		res.Pruned = append(res.Pruned, d.Version)
	}
	warns, err := s.installer.Commit(commit)
	if err != nil {
		return InstallResult{}, err
	}
	res.Version = version
	res.Notices = append(res.Notices, warns...)
	if inst.Exists {
		res.InFlight, res.Notices = s.inFlight(id, inst.Stages, newStages, res.Notices)
	}
	return res, nil
}

// inFlight finds unfinished tasks of any registered repository that use
// workflow id and have progress in a stage of oldStages that newStages lacks.
// It never fails: problems become notices.
func (s *Service) inFlight(id string, oldStages, newStages []string, notices []string) ([]InFlightWarning, []string) {
	var removed []string
	for _, st := range oldStages {
		if !slices.Contains(newStages, st) {
			removed = append(removed, st)
		}
	}
	if len(removed) == 0 {
		return nil, notices
	}
	reg, err := s.projects.LoadRegistry()
	if err != nil {
		return nil, append(notices, fmt.Sprintf("could not check tasks in progress: %v", err))
	}
	var out []InFlightWarning
	for _, env := range reg.Environments {
		tasks, err := s.tasks.ListTasks(env.Path)
		if err != nil {
			notices = append(notices, fmt.Sprintf("the check for tasks in progress is incomplete: could not read the tasks of %s: %v", env.Path, err))
			continue
		}
		sort.Slice(tasks, func(i, j int) bool { return tasks[i].Key < tasks[j].Key })
		for _, t := range tasks {
			if t.Workflow == nil || t.Workflow.ID != id || t.Status == task.Done || t.Status == task.Abandoned {
				continue
			}
			var lost []string
			for _, st := range removed {
				if ss := t.Workflow.Stages[st]; ss != nil && ss.State != workflow.Pending {
					lost = append(lost, st)
				}
			}
			if len(lost) > 0 {
				out = append(out, InFlightWarning{Env: env.Path, Task: t.Key, Stages: lost})
			}
		}
	}
	return out, notices
}

// safeFindings escapes control and formatting characters in the text of lint
// findings: messages and stage ids interpolate strings from the untrusted
// draft (stage ids, file names) that the caller will print.
func safeFindings(in []workflow.Finding) []workflow.Finding {
	out := make([]workflow.Finding, len(in))
	for i, f := range in {
		f.Stage, f.Message = workflow.SafeText(f.Stage), workflow.SafeText(f.Message)
		out[i] = f
	}
	return out
}

// checkBuiltinCopy says whether the installed folder can become a custom copy:
// a seeded built-in of this release that is not custom yet.
func (s *Service) checkBuiltinCopy(id string, inst ports.InstalledWorkflow) error {
	if workflow.IsProtected(id) {
		return workflow.ProtectedError(id)
	}
	if inst.Custom {
		return fmt.Errorf("%w: %s", ErrAlreadyCustom, id)
	}
	builtins, err := s.installer.BuiltinIDs()
	if err != nil {
		return err
	}
	if !slices.Contains(builtins, id) || !inst.Exists || !inst.Builtin {
		return fmt.Errorf("%w: %s", ErrNotBuiltin, id)
	}
	return nil
}

// InstallBuiltinCopy installs a draft as the custom copy of the seeded
// built-in req.ID (ADR-0019): the built-in folder is backed up and replaced by
// the draft as a custom workflow with the same id, and its content stays in
// the history. It refuses ids that are not seeded built-ins of this release,
// protected ids and folders that are already custom.
func (s *Service) InstallBuiltinCopy(ctx context.Context, req InstallRequest) (InstallResult, error) {
	if s.installer == nil {
		return InstallResult{}, ErrNoInstaller
	}
	if workflow.IsProtected(req.ID) {
		return InstallResult{}, workflow.ProtectedError(req.ID)
	}
	note, err := workflow.CheckNote(req.Note)
	if err != nil {
		return InstallResult{}, err
	}
	s.installMu.Lock()
	defer s.installMu.Unlock()
	snap, issues, err := s.installer.ReadDraft(req.DraftDir)
	if err != nil {
		return InstallResult{}, err
	}
	if len(issues) > 0 {
		return InstallResult{}, &DraftError{Issues: issues}
	}
	return s.installSnapshotAs(ctx, req.ID, snap, note, req.ExpectedHash, true)
}
