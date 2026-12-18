package creator_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// TestProduceAndUseCustomWorkflow goes through the creator's task contract
// with the real services, the real linter and a real temp repo and home:
// start a creator task, let "the agent" write a draft, approve install, use
// the new workflow for another task, then edit it and use the new version.
func TestProduceAndUseCustomWorkflow(t *testing.T) { // R8.S1, R8.S2, R8.S3
	ctx := context.Background()
	f := newFixture(t)

	// Create.
	c1 := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(c1.Key), "draft"), "review-notes", "first", "notes")
	awaitInstall(t, f, c1.Key, "First version")
	if _, err := f.approveInstall(c1.Key); err != nil {
		t.Fatal(err)
	}
	inst, _ := f.home.Installed("review-notes")
	if !inst.Custom || inst.Version != "1.0.0" {
		t.Fatalf("installed: %+v", inst)
	}

	// Use it: a second task selects it and its first stage is the draft's.
	u1, err := f.tasks.CreateManual(ctx, f.env, "use it", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, u1.Key, "review-notes"); err != nil {
		t.Fatal(err)
	}
	st, ok, _, err := f.wf.Next(ctx, f.env, u1.Key)
	if err != nil || !ok || st.ID != "notes" {
		t.Fatalf("next: %+v %v %v", st, ok, err)
	}

	// Edit: add a stage, install, and a new task gets the new stages.
	c2 := startTask(t, f, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "review-notes"})
	writeDraft(t, filepath.Join(f.taskDir(c2.Key), "draft"), "review-notes", "second", "notes", "summary")
	awaitInstall(t, f, c2.Key, "Added summary")
	res, err := f.approveInstall(c2.Key)
	if err != nil {
		t.Fatal(err)
	}
	inst, _ = f.home.Installed("review-notes")
	if inst.Version != "1.0.1" || len(inst.Index) != 2 || len(inst.Stages) != 2 {
		t.Fatalf("after edit: %+v (%s)", inst, res.Notice)
	}
	u2, err := f.tasks.CreateManual(ctx, f.env, "use it v2", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, u2.Key, "review-notes"); err != nil {
		t.Fatal(err)
	}
	eff, err := f.wf.Effective(ctx, f.env, u2.Key)
	if err != nil || len(eff.Stages) != 2 || eff.WorkflowVersion != "1.0.1" {
		t.Fatalf("effective: %+v %v", eff, err)
	}
	// The first task still sees that its workflow changed (adopt flow).
	v, err := f.wf.ForTask(ctx, f.env, u1.Key)
	if err != nil || !v.Changed {
		t.Errorf("first task: changed=%v %v", v.Changed, err)
	}
}
