package workflows_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

type rt struct{}

func (rt) Name() string { return "agent" }
func (rt) Detect(context.Context) (ports.RuntimeInfo, error) {
	return ports.RuntimeInfo{Version: "9", Supported: true}, nil
}

func setup(t *testing.T) (*workflows.Service, *fsstore.Home, environment.Environment, string) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	g := git.New()
	envs := environments.New(g, home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)
	ts := tasks.New(tasks.Deps{Git: g, Worktrees: g, Projects: home, Tasks: home, Sessions: home, Runtime: rt{}}, filepath.Join(base, "wt"))
	if _, err := ts.StartFromTicket(ctx, env, ticket.Ticket{Key: "ESM-1", Title: "t", Type: "Story"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	return workflows.New(home, home, home, "juan", func() time.Time { return now }), home, env, repo
}

func TestTaskWorkflowLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, home, env, repo := setup(t)
	v, err := svc.ForTask(ctx, env, "ESM-1")
	if err != nil || v.Err != nil || v.Workflow.ID != "software-development" || v.Changed {
		t.Fatalf("%+v %v", v, err)
	}
	tk, _ := home.GetTask(repo, "ESM-1")
	if tk.Workflow == nil || tk.Workflow.ResolvedHash != v.Workflow.Hash {
		t.Fatal("workflow state not persisted in task.yaml")
	}
	// Prompt for a gated stage is ignored (the hook blocked it).
	if ch, _ := svc.OnPrompt(ctx, env, "ESM-1", "/grimoire:implement-plan"); ch {
		t.Error("gated prompt changed state")
	}
	if ch, _ := svc.OnPrompt(ctx, env, "ESM-1", "/grimoire:plan please"); !ch {
		t.Error("plan prompt didn't mark in-progress")
	}
	write := func(name, body string) {
		_ = home.WriteArtifact(repo, "ESM-1", name, body)
	}
	write("plan.md", "# Plan v1")
	ch, err := svc.ScanArtifacts(ctx, env, "ESM-1")
	if err != nil || len(ch) != 1 || ch[0] != "planning" {
		t.Fatalf("scan: %v %v", ch, err)
	}
	if ch, _ := svc.ScanArtifacts(ctx, env, "ESM-1"); len(ch) != 0 {
		t.Error("unchanged artifact re-applied")
	}
	v, _ = svc.ForTask(ctx, env, "ESM-1")
	if v.State.State("planning").State != workflow.AwaitingApproval {
		t.Fatalf("%v", v.State.State("planning"))
	}
	if st, ready, _, _ := svc.Next(ctx, env, "ESM-1"); st.ID != "validation" || !ready {
		t.Errorf("next %s %v", st.ID, ready)
	}
	if err := svc.Approve(ctx, env, "ESM-1", "planning"); err != nil {
		t.Fatal(err)
	}
	v, _ = svc.ForTask(ctx, env, "ESM-1")
	ap := v.State.State("planning")
	if ap.State != workflow.Approved || ap.Approval.By != "juan" || len(ap.Approval.ArtifactSHA256) != 64 {
		t.Errorf("approval %+v", ap)
	}
	acts, _ := home.ReadActivity(repo, "ESM-1")
	if len(acts) == 0 || acts[len(acts)-1].Kind != "approved" || acts[len(acts)-1].Detail != "Planning: awaiting-approval → approved (by juan)" {
		t.Errorf("activity %+v", acts)
	}
	// Plan edited after approval → stale.
	write("plan.md", "# Plan v2")
	_, _ = svc.ScanArtifacts(ctx, env, "ESM-1")
	v, _ = svc.ForTask(ctx, env, "ESM-1")
	if !v.State.State("planning").Stale {
		t.Error("not stale")
	}
	// Reject writes feedback.md.
	if err := svc.Reject(ctx, env, "ESM-1", "planning", "Split step 3 in two."); err != nil {
		t.Fatal(err)
	}
	fb, _ := os.ReadFile(filepath.Join(repo, ".grimoire", "tasks", "ESM-1", "feedback.md"))
	if !strings.Contains(string(fb), "## Planning feedback") || !strings.Contains(string(fb), "Split step 3 in two.") {
		t.Errorf("feedback.md:\n%s", fb)
	}
}

func TestOverrideChangesTaskWorkflow(t *testing.T) {
	ctx := context.Background()
	svc, home, env, repo := setup(t)
	v, _ := svc.ForTask(ctx, env, "ESM-1")
	p, err := svc.ScaffoldOverride(ctx, env, "software-development")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(p)
	_ = os.MkdirAll(filepath.Join(dir, "stages", "implementation"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "stages", "implementation", "extra.md"), []byte("Run make lint.\n"), 0o644)
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(b), "  stages: {}", "  stages:\n    implementation:\n      instructions: { mode: append, file: stages/implementation/extra.md }", 1)), 0o644)

	list, _ := svc.List(ctx, env)
	if len(list) != 3 || !list[1].Overridden || list[1].ID != "software-development" || !list[1].Default {
		t.Errorf("list %+v", list)
	}
	v2, _ := svc.ForTask(ctx, env, "ESM-1")
	if !v2.Changed || v2.Workflow.Hash == v.Workflow.Hash {
		t.Error("task should see the changed workflow")
	}
	if err := svc.Adopt(ctx, env, "ESM-1"); err != nil {
		t.Fatal(err)
	}
	if v3, _ := svc.ForTask(ctx, env, "ESM-1"); v3.Changed {
		t.Error("adopt didn't stick")
	}
	_ = home
	_ = repo
}
