package workflows

import (
	"context"
	"errors"
	"fmt"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// ErrNotAuditable means the workflow can't be audited; the message says why.
var ErrNotAuditable = errors.New("this workflow can't be audited")

// Auditable reports whether the workflow auditor can audit this workflow:
// a global workflow (custom or a seeded built-in) that loaded, is not
// protected, not defined in the repository and not overridden in it. When it
// can't, why says so, for the developer.
func (s Summary) Auditable() (ok bool, why string) {
	switch {
	case s.Source == workflow.Protected:
		return false, s.ID + " is a protected built-in: only a release changes it, so it isn't audited"
	case s.Source == workflow.Local && !s.Overridden:
		return false, s.ID + " is defined in this repository: audits cover global workflows"
	case s.Overridden:
		return false, s.ID + " is overridden in this repository: the repository copy wins, so audits (global workflows only) would not describe what runs here"
	case s.Err != nil:
		return false, s.ID + " has errors: repair it first (a custom workflow with e), then audit it"
	}
	return true, ""
}

// AuditTarget reads the installed workflow id for an audit session and
// checks, again, that it can be audited (it may have changed since the row
// was drawn).
func (s *Service) AuditTarget(ctx context.Context, env environment.Environment, id string) (workflow.AuditTarget, error) {
	if s.installer == nil {
		return workflow.AuditTarget{}, ErrNoInstaller
	}
	if !workflow.ValidID(id) {
		return workflow.AuditTarget{}, fmt.Errorf("%w: %q is not a workflow id", ErrNotAuditable, workflow.SafeText(id))
	}
	if workflow.IsProtected(id) {
		return workflow.AuditTarget{}, fmt.Errorf("%w: %w", ErrNotAuditable, workflow.ProtectedError(id))
	}
	list, err := s.List(ctx, env)
	if err != nil {
		return workflow.AuditTarget{}, err
	}
	var sum *Summary
	for i := range list {
		if list[i].ID == id {
			sum = &list[i]
		}
	}
	if sum == nil {
		return workflow.AuditTarget{}, fmt.Errorf("%w: %s is not installed", ErrNotAuditable, id)
	}
	if ok, why := sum.Auditable(); !ok {
		return workflow.AuditTarget{}, fmt.Errorf("%w: %s", ErrNotAuditable, why)
	}
	inst, err := s.installer.Installed(id)
	if err != nil {
		return workflow.AuditTarget{}, err
	}
	if !inst.Exists || (!inst.Custom && !inst.Builtin) {
		return workflow.AuditTarget{}, fmt.Errorf("%w: %s is not a custom or seeded built-in workflow folder", ErrNotAuditable, id)
	}
	e, err := s.Resolve(ctx, env, id)
	if err != nil {
		return workflow.AuditTarget{}, fmt.Errorf("%w: %w", ErrNotAuditable, err)
	}
	t := workflow.AuditTarget{ID: id, Kind: workflow.AuditBuiltin, Base: workflow.ContentHash(inst.Snapshot), Snapshot: inst.Snapshot, Protocols: e.Protocols}
	if inst.Custom {
		t.Kind, t.Index = workflow.AuditCustom, inst.Index
	}
	return t, nil
}
