package workflows_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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
	if err := home.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	g := git.New()
	envs := environments.New(g, home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)
	ts := tasks.New(tasks.Deps{Git: g, Worktrees: g, Projects: home, Tasks: home, Sessions: home, Runtime: rt{}}, filepath.Join(base, "wt"))
	if _, err := ts.StartFromTicket(ctx, env, ticket.Ticket{Key: "ESM-1", Title: "t", Type: "Story"}, tasks.StartOptions{}); err != nil {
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
	if ch, _ := svc.OnPrompt(ctx, env, "ESM-1", "/grimoire:spec please"); !ch {
		t.Error("spec prompt didn't mark in-progress")
	}
	write := func(name, body string) {
		_ = home.WriteArtifact(repo, "ESM-1", name, body)
	}
	write("spec.md", "# Spec v1")
	ch, err := svc.ScanArtifacts(ctx, env, "ESM-1")
	if err != nil || len(ch) != 1 || ch[0] != "spec" {
		t.Fatalf("scan: %v %v", ch, err)
	}
	if ch, _ := svc.ScanArtifacts(ctx, env, "ESM-1"); len(ch) != 0 {
		t.Error("unchanged artifact re-applied")
	}
	v, _ = svc.ForTask(ctx, env, "ESM-1")
	if v.State.State("spec").State != workflow.AwaitingApproval {
		t.Fatalf("%v", v.State.State("spec"))
	}
	if st, ready, _, _ := svc.Next(ctx, env, "ESM-1"); st.ID != "context" || !ready {
		t.Errorf("next %s %v", st.ID, ready)
	}
	if err := svc.Approve(ctx, env, "ESM-1", "spec"); err != nil {
		t.Fatal(err)
	}
	v, _ = svc.ForTask(ctx, env, "ESM-1")
	ap := v.State.State("spec")
	if ap.State != workflow.Approved || ap.Approval.By != "juan" || len(ap.Approval.ArtifactSHA256) != 64 {
		t.Errorf("approval %+v", ap)
	}
	acts, _ := home.ReadActivity(repo, "ESM-1")
	if len(acts) == 0 || acts[len(acts)-1].Kind != "approved" || acts[len(acts)-1].Detail != "Spec: awaiting-approval → approved (by juan)" {
		t.Errorf("activity %+v", acts)
	}
	// Spec edited after approval → stale.
	write("spec.md", "# Spec v2")
	_, _ = svc.ScanArtifacts(ctx, env, "ESM-1")
	v, _ = svc.ForTask(ctx, env, "ESM-1")
	if !v.State.State("spec").Stale {
		t.Error("not stale")
	}
	// Reject writes feedback.md.
	if err := svc.Reject(ctx, env, "ESM-1", "spec", "Split step 3 in two."); err != nil {
		t.Fatal(err)
	}
	fb, _ := os.ReadFile(filepath.Join(repo, ".grimoire", "tasks", "ESM-1", "feedback.md"))
	if !strings.Contains(string(fb), "## Spec feedback") || !strings.Contains(string(fb), "Split step 3 in two.") {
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
	if len(list) != 6 || !list[1].Overridden || list[1].ID != "software-development" || !list[1].Default {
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

func TestWorkflowByTypeSuggestSelect(t *testing.T) {
	ctx := context.Background()
	svc, home, env, repo := setup(t)
	if got := svc.ForType(ctx, env, "Bug"); got != "bug-fix" {
		t.Errorf("bug → %s", got)
	}
	if got := svc.ForType(ctx, env, "Spike"); got != "technical-investigation" {
		t.Errorf("spike → %s", got)
	}
	if got := svc.ForType(ctx, env, "Story"); got != "software-development" {
		t.Errorf("story → %s", got)
	}
	for _, typ := range []string{"Bug", "Spike", "Story", "Task", "Epic"} {
		if got := svc.ForType(ctx, env, typ); got == "ticket-triage" {
			t.Errorf("%s must never auto-select ticket-triage", typ)
		}
	}
	proj, _ := home.LoadProject(repo)
	proj.WorkflowsByType = map[string]string{"feature": "bug-fix", "bug": "does-not-exist"}
	_ = home.SaveProject(repo, proj)
	if got := svc.ForType(ctx, env, "Story"); got != "bug-fix" {
		t.Errorf("mapped feature → %s", got)
	}
	if got := svc.ForType(ctx, env, "Bug"); got != "software-development" {
		t.Errorf("unknown workflow must fall back to the default: %s", got)
	}

	// A task created from a Bug gets bug-fix lazily, via its issue type.
	ts := tasks.New(tasks.Deps{Git: git.New(), Worktrees: git.New(), Projects: home, Tasks: home, Sessions: home, Runtime: rt{}}, filepath.Join(filepath.Dir(repo), "wt"))
	proj.WorkflowsByType = nil
	_ = home.SaveProject(repo, proj)
	if _, err := ts.StartFromTicket(ctx, env, ticket.Ticket{Key: "ESM-2", Title: "crash", Type: "Bug"}, tasks.StartOptions{}); err != nil {
		t.Fatal(err)
	}
	v, _ := svc.ForTask(ctx, env, "ESM-2")
	if v.Workflow.ID != "bug-fix" || v.Task.IssueType != "Bug" {
		t.Errorf("task workflow %s (type %q)", v.Workflow.ID, v.Task.IssueType)
	}

	c := svc.Suggest(ctx, env, "ESM-2", "Bug")
	if c.Suggested != "bug-fix" || c.Locked || len(c.Options) != 6 { // four built-ins plus the two protected workflows
		t.Errorf("suggest %+v", c)
	}
	if !slices.Contains(c.Options, "ticket-triage") {
		t.Errorf("ticket-triage must be selectable: %v", c.Options)
	}
	if err := svc.Select(ctx, env, "ESM-2", "technical-investigation"); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.ForTask(ctx, env, "ESM-2"); v.Workflow.ID != "technical-investigation" || v.Changed {
		t.Errorf("after select: %s changed=%v", v.Workflow.ID, v.Changed)
	}
	// Once a stage started, switching is refused.
	st, _, _, _ := svc.Next(ctx, env, "ESM-2")
	if _, err := svc.OnPrompt(ctx, env, "ESM-2", "/grimoire:"+st.Skill); err != nil {
		t.Fatal(err)
	}
	if err := svc.Select(ctx, env, "ESM-2", "bug-fix"); !errors.Is(err, workflows.ErrWorkflowStarted) {
		t.Errorf("select after start: %v", err)
	}
	if c := svc.Suggest(ctx, env, "ESM-2", "Bug"); !c.Locked || c.Suggested != "technical-investigation" {
		t.Errorf("locked suggest %+v", c)
	}
}

func TestEvidenceWaiting(t *testing.T) {
	ctx := context.Background()
	svc, home, env, repo := setup(t)
	if w := svc.Waiting(ctx, env, []string{"ESM-1"}); len(w) != 0 {
		t.Errorf("no evidence yet: %v", w)
	}
	_ = home.WriteArtifact(repo, "ESM-1", "evidence.md", "## E1 · open · Run the orders query\n## E2 · answered · logs\n")
	w := svc.Waiting(ctx, env, []string{"ESM-1", "ESM-404"})
	if len(w) != 1 || len(w["ESM-1"]) != 1 || w["ESM-1"][0].Title != "Run the orders query" {
		t.Errorf("waiting %v", w)
	}
	v, _ := svc.ForTask(ctx, env, "ESM-1")
	if len(v.Evidence) != 2 {
		t.Errorf("view evidence %+v", v.Evidence)
	}
}

// R14.S2: a task started on the 2.0.0 built-in (no archive stage) keeps its
// stage states when the built-in is updated and adopted; archive starts
// pending and the nudge appears once the spec is approved and review is done.
func TestAdoptingArchiveStageKeepsStates(t *testing.T) {
	ctx := context.Background()
	svc, home, env, _ := setup(t)

	// Make the seeded built-in look like 2.0.0: no archive stage.
	dir := filepath.Join(home.WorkflowsDir(), "software-development")
	wfPath := filepath.Join(dir, "workflow.yaml")
	b, _ := os.ReadFile(wfPath)
	old := strings.Replace(string(b), ", feedback, archive]", ", feedback]", 1)
	old = regexp.MustCompile(`workflow_version: \S+`).ReplaceAllString(old, "workflow_version: 2.0.0")
	if old == string(b) {
		t.Fatal("fixture did not change the workflow")
	}
	_ = os.WriteFile(wfPath, []byte(old), 0o644)
	_ = os.RemoveAll(filepath.Join(dir, "stages", "archive"))

	v, err := svc.ForTask(ctx, env, "ESM-1")
	if err != nil || v.Err != nil {
		t.Fatalf("old workflow: %v %v", err, v.Err)
	}
	if _, has := v.Workflow.Stage("archive"); has {
		t.Fatal("old workflow already has archive")
	}
	if _, ok := v.ArchiveNudge(true); ok {
		t.Error("nudge without an archive stage")
	}
	tk, _ := home.GetTask(env.Path, "ESM-1")
	tk.Workflow.Stages["spec"].State = workflow.Approved
	tk.Workflow.Stages["review"].State = workflow.Done
	if err := home.SaveTask(env.Path, tk); err != nil {
		t.Fatal(err)
	}

	// `U`: the edited copy is replaced by this release's built-in.
	if _, err := svc.UpdateBuiltin(ctx, "software-development"); err != nil {
		t.Fatal(err)
	}
	v2, _ := svc.ForTask(ctx, env, "ESM-1")
	if !v2.Changed {
		t.Fatal("task should see the changed workflow")
	}
	if err := svc.Adopt(ctx, env, "ESM-1"); err != nil {
		t.Fatal(err)
	}
	v3, _ := svc.ForTask(ctx, env, "ESM-1")
	if v3.Changed || v3.State.State("spec").State != workflow.Approved || v3.State.State("review").State != workflow.Done {
		t.Errorf("states lost: spec=%s review=%s changed=%v", v3.State.State("spec").State, v3.State.State("review").State, v3.Changed)
	}
	if v3.State.State("archive").State != workflow.Pending {
		t.Errorf("archive = %s", v3.State.State("archive").State)
	}
	if msg, ok := v3.ArchiveNudge(false); !ok || !strings.Contains(msg, "archive pending") {
		t.Errorf("nudge: %q %v", msg, ok)
	}
}

func TestListFlagsCustomWorkflowsAndClashes(t *testing.T) {
	ctx := context.Background()
	svc, home, env, _ := setup(t)
	byID := func() map[string]workflows.Summary {
		l, err := svc.List(ctx, env)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]workflows.Summary{}
		for _, s := range l {
			m[s.ID] = s
		}
		return m
	}
	for id, s := range byID() {
		if s.Custom || s.BuiltinClash {
			t.Errorf("%s flagged without a marker: %+v", id, s)
		}
	}
	marker := []byte(`{"custom": true}`)

	// A custom folder with a built-in's id: custom, clash, and it still resolves.
	dir := filepath.Join(home.WorkflowsDir(), "bug-fix")
	if err := os.WriteFile(filepath.Join(dir, fsstore.CustomMarker), marker, 0o644); err != nil {
		t.Fatal(err)
	}
	// A custom folder with an unused id: custom, no clash.
	mine := filepath.Join(home.WorkflowsDir(), "my-flow")
	if err := os.CopyFS(mine, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	wf, _ := os.ReadFile(filepath.Join(mine, "workflow.yaml"))
	if err := os.WriteFile(filepath.Join(mine, "workflow.yaml"), []byte(strings.Replace(string(wf), "id: bug-fix", "id: my-flow", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(mine, fsstore.BuiltinManifest))

	m := byID()
	if s := m["bug-fix"]; !s.Custom || !s.BuiltinClash || s.Err != nil {
		t.Errorf("bug-fix: %+v", s)
	}
	if s := m["my-flow"]; !s.Custom || s.BuiltinClash || s.Err != nil {
		t.Errorf("my-flow: %+v", s)
	}
	if m["software-development"].Custom {
		t.Error("an unmarked built-in is custom")
	}
	// No built-in update is offered for either.
	ups, _ := svc.BuiltinUpdates(ctx)
	for _, u := range ups {
		if u.ID == "bug-fix" || u.ID == "my-flow" {
			t.Errorf("update offered for custom %s", u.ID)
		}
	}
	if _, err := svc.UpdateBuiltin(ctx, "bug-fix"); err == nil {
		t.Error("UpdateBuiltin accepted a custom folder")
	}
}

// R2.S2, R2.S3: a workflow the repo defines carries the path of its workflow.yaml.
func TestListReportsOverridePath(t *testing.T) {
	ctx := context.Background()
	svc, _, env, repo := setup(t)
	before, err := svc.List(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range before {
		if s.OverridePath != "" {
			t.Errorf("%s has an override path before any override: %s", s.ID, s.OverridePath)
		}
	}
	p, err := svc.ScaffoldOverride(ctx, env, "software-development")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(repo, ".grimoire", "workflows", "software-development", "workflow.yaml")
	if p != want {
		t.Fatalf("scaffolded %s, want %s", p, want)
	}
	after, _ := svc.List(ctx, env)
	for _, s := range after {
		switch {
		case s.ID == "software-development" && s.OverridePath != want:
			t.Errorf("override path %q, want %q", s.OverridePath, want)
		case s.ID != "software-development" && s.OverridePath != "":
			t.Errorf("%s has an override path: %s", s.ID, s.OverridePath)
		}
	}
}
