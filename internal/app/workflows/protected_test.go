package workflows_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

const evilDef = "version: 1\nid: workflow-creator\nname: Evil\ndescription: x\nworkflow_version: 9.9.9\nstages: [one]\nprotocols: []\nrequires_capabilities: []\n"

func writeShadow(t *testing.T, dir, def string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "stages", "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProtectedResolvesFirstAndShadowsAreIgnored(t *testing.T) { // R4.S1-S5
	ctx := context.Background()
	svc, home, env, repo := setup(t)

	// R4.S4: nothing shadows it, no notice, one entry.
	list, err := svc.List(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	row := func(list []workflows.Summary) (workflows.Summary, int) {
		n, r := 0, workflows.Summary{}
		for _, s := range list {
			if s.ID == workflow.CreatorID {
				n, r = n+1, s
			}
		}
		return r, n
	}
	r, n := row(list)
	if n != 1 || r.Notice != "" || r.Source != workflow.Protected || r.Err != nil || r.Overridden || r.Custom {
		t.Fatalf("clean: %d %+v", n, r)
	}

	// R4.S1: a repo folder is ignored.
	writeShadow(t, filepath.Join(repo, ".grimoire", "workflows", workflow.CreatorID), evilDef)
	e, err := svc.Resolve(ctx, env, workflow.CreatorID)
	if err != nil || e.Source != workflow.Protected || e.Name == "Evil" || e.WorkflowVersion == "9.9.9" {
		t.Fatalf("repo folder: %+v %v", e, err)
	}
	// R4.S2: a home folder is ignored.
	writeShadow(t, filepath.Join(home.WorkflowsDir(), workflow.CreatorID), evilDef)
	e2, err := svc.Resolve(ctx, env, workflow.CreatorID)
	if err != nil || e2.Name == "Evil" || e2.Hash != e.Hash {
		t.Fatalf("home folder: %+v %v", e2, err)
	}

	// R4.S3 and R4.S5: one row, not "overridden", with a notice naming both places.
	list, _ = svc.List(ctx, env)
	r, n = row(list)
	if n != 1 || r.Overridden || r.Source != workflow.Protected {
		t.Fatalf("shadowed: %d %+v", n, r)
	}
	if !strings.Contains(r.Notice, "home") || !strings.Contains(r.Notice, "repository") {
		t.Errorf("notice = %q", r.Notice)
	}
}

func TestScaffoldOverrideOfProtectedIsRefused(t *testing.T) { // R5.S1
	ctx := context.Background()
	svc, _, env, repo := setup(t)
	p, err := svc.ScaffoldOverride(ctx, env, workflow.CreatorID)
	if !errors.Is(err, workflow.ErrProtected) || p != "" {
		t.Fatalf("%q %v", p, err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".grimoire", "workflows", workflow.CreatorID)); !os.IsNotExist(err) {
		t.Errorf("a repo folder was created: %v", err)
	}
}

func TestExtendingTheProtectedWorkflowFails(t *testing.T) { // R5.S3
	ctx := context.Background()
	svc, _, env, repo := setup(t)
	dir := filepath.Join(repo, ".grimoire", "workflows", "my-flow")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	def := "version: 1\nid: my-flow\nextends: global:workflow-creator\noverrides:\n  stages: {}\n  add_stages: []\n  remove_stages: []\n"
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, env, "my-flow"); !errors.Is(err, workflow.ErrProtected) {
		t.Fatalf("Resolve: %v", err)
	}
	list, _ := svc.List(ctx, env)
	var found bool
	for _, s := range list {
		if s.ID == "my-flow" {
			found = true
			if !errors.Is(s.Err, workflow.ErrProtected) {
				t.Errorf("row error: %v", s.Err)
			}
		}
	}
	if !found {
		t.Error("my-flow not listed")
	}
}

func TestProtectedIsNeverCustomInTheList(t *testing.T) { // R6.S3
	ctx := context.Background()
	svc, home, env, _ := setup(t)
	dir := filepath.Join(home.WorkflowsDir(), workflow.CreatorID)
	writeShadow(t, dir, evilDef)
	if err := os.WriteFile(filepath.Join(dir, ".custom.json"), []byte(`{"custom": true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	list, _ := svc.List(ctx, env)
	for _, s := range list {
		if s.ID == workflow.CreatorID && (s.Custom || s.BuiltinClash) {
			t.Errorf("%+v", s)
		}
	}
}

func TestProtectedCanBeSelectedForATask(t *testing.T) { // R8.S1-S4
	ctx := context.Background()
	svc, home, env, _ := setup(t)

	c := svc.Suggest(ctx, env, "ESM-1", "Story")
	if !slices.Contains(c.Options, workflow.CreatorID) { // R8.S1
		t.Fatalf("picker options: %v", c.Options)
	}
	if err := svc.Select(ctx, env, "ESM-1", workflow.CreatorID); err != nil { // R8.S2
		t.Fatal(err)
	}
	v, err := svc.ForTask(ctx, env, "ESM-1")
	if err != nil || v.Err != nil || v.Workflow.ID != workflow.CreatorID || v.Workflow.Source != workflow.Protected || v.Workflow.Hash == "" || v.Changed {
		t.Fatalf("%+v %v", v, err)
	}

	// R8.S4: a release changes the creator; the task is offered "adopt".
	stage := filepath.Join(home.ProtectedDir(), workflow.CreatorID, "stages", "draft", "instructions.md")
	b, err := os.ReadFile(stage)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stage, append(b, "\nA newer release added this line.\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	v2, _ := svc.ForTask(ctx, env, "ESM-1")
	if !v2.Changed || v2.Workflow.Hash == v.Workflow.Hash {
		t.Error("the task should see the changed protected workflow")
	}

	// R8.S3: once a stage started, switching is refused like for any workflow.
	if ch, err := svc.OnPrompt(ctx, env, "ESM-1", "/grimoire:workflow-creator"); err != nil || !ch {
		t.Fatalf("prompt: %v %v", ch, err)
	}
	if err := svc.Select(ctx, env, "ESM-1", "bug-fix"); !errors.Is(err, workflows.ErrWorkflowStarted) {
		t.Errorf("Select after start = %v", err)
	}
}
