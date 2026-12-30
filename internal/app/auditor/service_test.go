package auditor_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/auditor"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// installCustom installs a custom workflow my-flow with two stages.
func (f *fixture) installCustom(t *testing.T, id string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, dir, id, "Be careful.", "one", "two")
	if _, err := f.wf.Install(context.Background(), workflows.InstallRequest{DraftDir: dir, ID: id}); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (f *fixture) noTasks(t *testing.T) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(f.repo, ".grimoire", "tasks", "LOCAL-1")); err == nil {
		t.Error("a task was created")
	}
}

// R6.S1, R7.S1, R7.S2: a custom workflow.
func TestStartCustom(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.installCustom(t, "my-flow")
	tk, err := f.au.Start(ctx, f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Key != "LOCAL-1" || tk.Title != auditor.TitlePrefix+"my-flow" {
		t.Fatalf("%+v", tk)
	}
	got, err := f.home.GetTask(f.repo, tk.Key)
	if err != nil || got.Workflow == nil || got.Workflow.ID != workflow.AuditorID || got.Workflow.ResolvedHash == "" {
		t.Fatalf("workflow not selected: %+v %v", got.Workflow, err)
	}
	if st, err := os.Stat(tk.Worktree.Path); err != nil || !st.IsDir() {
		t.Fatalf("worktree: %v", err)
	}
	dir := f.taskDir(tk.Key)
	req, err := workflow.ParseAuditRequest(readFile(t, filepath.Join(dir, workflow.AuditRequestFile)))
	inst0, _ := f.home.Installed("my-flow")
	if err != nil || req != (workflow.AuditRequest{Kind: workflow.AuditCustom, Workflow: "my-flow", Base: workflow.ContentHash(inst0.Snapshot), Mode: workflow.AuditModeAudit}) {
		t.Fatalf("request %+v %v", req, err)
	}
	inst, _ := f.home.Installed("my-flow")
	for _, file := range inst.Snapshot.Files {
		if readFile(t, filepath.Join(dir, "reference", "current", filepath.FromSlash(file.Path))) != string(file.Data) {
			t.Errorf("reference/current/%s differs", file.Path)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "reference", "current", ".custom.json")); err == nil {
		t.Error("the marker was staged")
	}
	if !strings.Contains(readFile(t, filepath.Join(dir, "reference", "history", "index.yaml")), "versions:") {
		t.Error("no history index")
	}
	st, ok, _, err := f.wf.Next(ctx, f.env, tk.Key)
	if err != nil || !ok || st.ID != "scope" {
		t.Errorf("next: %+v %v %v", st, ok, err)
	}
}

// R6.S2: a seeded built-in, with its protocols and no history.
func TestStartBuiltin(t *testing.T) {
	f := newFixture(t)
	tk, err := f.au.Start(context.Background(), f.env, "bug-fix")
	if err != nil {
		t.Fatal(err)
	}
	dir := f.taskDir(tk.Key)
	req, _ := workflow.ParseAuditRequest(readFile(t, filepath.Join(dir, workflow.AuditRequestFile)))
	inst, _ := f.home.Installed("bug-fix")
	if want := (workflow.AuditRequest{Kind: workflow.AuditBuiltin, Workflow: "bug-fix", Base: workflow.ContentHash(inst.Snapshot), Mode: workflow.AuditModeAudit}); req != want {
		t.Fatalf("%+v, want %+v", req, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "reference", "current", "workflow.yaml")); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reference", "current", ".builtin.json")); err == nil {
		t.Error("the built-in manifest was staged")
	}
	if _, err := os.Stat(filepath.Join(dir, "reference", "history")); err == nil {
		t.Error("a built-in has no history to stage")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "reference", "protocols"))
	if len(entries) == 0 {
		t.Error("the shared protocols were not staged")
	}
}

// R6.S3-R6.S5, R7.S3, R7.S4: refusals create nothing.
func TestStartRefusals(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	for _, id := range []string{workflow.CreatorID, workflow.AuditorID, "nope", "../x", "a\nb"} {
		if _, err := f.au.Start(ctx, f.env, id); !errors.Is(err, workflows.ErrNotAuditable) {
			t.Errorf("%q: %v", id, err)
		}
	}
	// repo-local and overridden
	local := filepath.Join(f.repo, ".grimoire", "workflows", "local-flow")
	writeDraft(t, local, "local-flow", "x.", "one")
	if _, err := f.au.Start(ctx, f.env, "local-flow"); !errors.Is(err, workflows.ErrNotAuditable) {
		t.Errorf("local: %v", err)
	}
	if _, err := f.wf.ScaffoldOverride(ctx, f.env, "bug-fix"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.au.Start(ctx, f.env, "bug-fix"); !errors.Is(err, workflows.ErrNotAuditable) {
		t.Errorf("overridden: %v", err)
	}
	// invalid custom workflow
	f.installCustom(t, "broken-flow")
	if err := os.WriteFile(filepath.Join(f.home.WorkflowsDir(), "broken-flow", "stages", "one", "stage.yaml"), []byte("nonsense: ["), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.au.Start(ctx, f.env, "broken-flow"); !errors.Is(err, workflows.ErrNotAuditable) {
		t.Errorf("invalid: %v", err)
	}
	f.noTasks(t)
}

type failSelect struct{ auditor.Workflows }

func (failSelect) Select(context.Context, environment.Environment, string, string) error {
	return errors.New("boom")
}

// R6.S8, R7.S6: a failure after the task exists returns it with the error.
func TestStartSelectFails(t *testing.T) {
	f := newFixture(t)
	au := auditor.New(f.tasks, failSelect{f.wf}, f.home)
	tk, err := au.Start(context.Background(), f.env, "bug-fix")
	if err == nil || !strings.Contains(err.Error(), "select workflow-auditor") || tk.Key == "" {
		t.Fatalf("%+v %v", tk, err)
	}
	if _, err := f.home.GetTask(f.repo, tk.Key); err != nil {
		t.Errorf("the task is not listed: %v", err)
	}
}

// R7.S5: two audits get their own keys, folders and worktrees.
func TestStartTwice(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.au.Start(ctx, f.env, "bug-fix")
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.au.Start(ctx, f.env, "ticket-triage")
	if err != nil {
		t.Fatal(err)
	}
	if a.Key == b.Key || a.Worktree.Path == b.Worktree.Path || f.taskDir(a.Key) == f.taskDir(b.Key) {
		t.Errorf("%+v %+v", a, b)
	}
}
