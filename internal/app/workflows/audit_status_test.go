package workflows_test

import (
	"context"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func auditRecord(t *testing.T, id, hash string, rubric int, model string) workflow.AuditRecord {
	t.Helper()
	rep := workflow.AuditReport{RubricVersion: rubric, Model: model}
	for _, d := range workflow.AuditDimensions {
		rep.Levels = append(rep.Levels, workflow.AuditLevel{Dimension: d.ID, Level: 75, Reason: "r"})
	}
	rec := workflow.NewAuditRecord(id, workflow.AuditBuiltin, "2026-12-30T10:00:00Z", hash, rep)
	rec.RubricVersion = rubric
	return rec
}

// R12.S1-R12.S6: the audit status of each row.
func TestListAuditStatus(t *testing.T) {
	ctx := context.Background()
	svc, home, env, _ := setup(t)
	svc.WithInstaller(home).WithAuditStore(home).WithModel("current-model")
	row := func(id string) workflows.Summary {
		list, err := svc.List(ctx, env)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.ID == id {
				return s
			}
		}
		t.Fatalf("no row %s", id)
		return workflows.Summary{}
	}
	if row("bug-fix").Audit != nil { // S4
		t.Error("never audited, yet a status")
	}
	inst, _ := home.Installed("bug-fix")
	hash := workflow.ContentHash(inst.Snapshot)

	if err := home.WriteAudit(auditRecord(t, "bug-fix", hash, workflow.AuditRubricVersion, "old-model")); err != nil {
		t.Fatal(err)
	}
	a := row("bug-fix").Audit // S1, S5
	if a == nil || a.Due || a.Total != 75 || a.Band != workflow.BandNeedsWork || len(a.Dimensions) != 8 {
		t.Fatalf("fresh: %+v", a)
	}
	if !strings.Contains(a.ModelNote, "old-model") || !strings.Contains(a.ModelNote, "current-model") {
		t.Errorf("model note %q", a.ModelNote)
	}

	if err := home.WriteAudit(auditRecord(t, "bug-fix", hash, workflow.AuditRubricVersion, "unknown")); err != nil {
		t.Fatal(err)
	}
	if a := row("bug-fix").Audit; a.ModelNote != "" || a.Due {
		t.Errorf("unknown model must not add a note or change the due state: %+v", a)
	}

	if err := home.WriteAudit(auditRecord(t, "bug-fix", hash, workflow.AuditRubricVersion+1, "m")); err != nil { // S2
		t.Fatal(err)
	}
	if a := row("bug-fix").Audit; !a.Due || !strings.Contains(a.Why, "rubric") {
		t.Errorf("rubric: %+v", a)
	}

	if err := home.WriteAudit(auditRecord(t, "bug-fix", "sha256:"+strings.Repeat("a", 64), workflow.AuditRubricVersion, "m")); err != nil { // S3
		t.Fatal(err)
	}
	if a := row("bug-fix").Audit; !a.Due || !strings.Contains(a.Why, "changed") {
		t.Errorf("changed: %+v", a)
	}

	// S6: protected rows never carry a status, even with a record under their id.
	if err := home.WriteAudit(auditRecord(t, workflow.CreatorID, hash, workflow.AuditRubricVersion, "m")); err != nil {
		t.Fatal(err)
	}
	if row(workflow.CreatorID).Audit != nil {
		t.Error("a protected row has an audit status")
	}
}
