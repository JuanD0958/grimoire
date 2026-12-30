package auditor_test

import (
	"context"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// R11.S2, R12 end to end: audit with an edit (the record is then due, since the
// workflow changed), audit again without an edit (fresh), then a rubric bump.
func TestAuditEndToEnd(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	if _, err := f.approve(key); err != nil {
		t.Fatal(err)
	}
	row := func() *struct{ due bool } {
		list, err := f.wf.List(ctx, f.env)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range list {
			if s.ID == "my-flow" && s.Audit != nil {
				return &struct{ due bool }{s.Audit.Due}
			}
		}
		return nil
	}
	if r := row(); r == nil || !r.due {
		t.Fatalf("after an audit with an edit the record is for the old content: %+v", r)
	}

	tk, err := f.au.Start(ctx, f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, tk.Key, "audit.yaml", auditYAML(100))
	f.awaitAccept(t, tk.Key, "none")
	if _, err := f.approve(tk.Key); err != nil {
		t.Fatal(err)
	}
	if r := row(); r == nil || r.due {
		t.Fatalf("a fresh audit is due: %+v", r)
	}
	rec, ok := f.record(t, "my-flow")
	if !ok || rec.Total != 100 {
		t.Fatalf("%+v", rec)
	}
	rec.RubricVersion = workflow.AuditRubricVersion + 1 // a release raised the rubric version
	if err := f.home.WriteAudit(rec); err != nil {
		t.Fatal(err)
	}
	if r := row(); r == nil || !r.due {
		t.Fatalf("an old rubric is not due: %+v", r)
	}
}
