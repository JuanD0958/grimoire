package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func TestBuiltinWorkflowsSeedAndResolve(t *testing.T) {
	root := filepath.Join(tempDir(t), ".grimoire")
	h, _ := NewHome(root, config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	ids, err := h.ListGlobalWorkflows()
	if err != nil || strings.Join(ids, ",") != "bug-fix,software-development,technical-investigation,ticket-triage" {
		t.Fatalf("%v %v", ids, err)
	}
	for _, id := range ids {
		l, err := h.LoadGlobalWorkflow(id)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		e, err := workflow.Resolve(l, nil)
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		for _, s := range e.Stages {
			if strings.TrimSpace(s.Instructions) == "" {
				t.Errorf("%s/%s has no instructions", id, s.ID)
			}
		}
	}
	sd, _ := h.LoadGlobalWorkflow("software-development")
	e, _ := workflow.Resolve(sd, nil)
	skills := []string{}
	for _, s := range e.Stages {
		skills = append(skills, s.Skill)
	}
	if strings.Join(skills, ",") != "context,spec,plan,implement-plan,verify,review,address-feedback" {
		t.Errorf("ADR-0013 skills: %v", skills)
	}
	if len(e.Protocols) != 3 || e.Protocols[1].Name != "checkpoints" {
		t.Errorf("protocols %+v", e.Protocols)
	}
	// User edits to a seeded workflow survive re-init.
	p := filepath.Join(h.WorkflowsDir(), "bug-fix", "workflow.yaml")
	_ = os.WriteFile(p, []byte("# mine\n"+mustRead(t, p)), 0o644)
	_, _ = h.Init()
	if !strings.HasPrefix(mustRead(t, p), "# mine") {
		t.Error("seed overwrote user edits")
	}
}

func mustRead(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestLocalOverride(t *testing.T) {
	root := filepath.Join(tempDir(t), ".grimoire")
	h, _ := NewHome(root, config.Defaults("rt", nil))
	_, _ = h.Init()
	repo := tempDir(t)
	p, err := h.ScaffoldOverride(repo, "software-development")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.ScaffoldOverride(repo, "software-development"); err == nil {
		t.Error("scaffold twice")
	}
	dir := filepath.Dir(p)
	_ = os.MkdirAll(filepath.Join(dir, "stages", "implementation"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "stages", "implementation", "extra.md"), []byte("Run `make lint` before finishing.\n"), 0o644)
	cfg := strings.Replace(mustRead(t, p), "  stages: {}", "  stages:\n    implementation:\n      instructions: { mode: append, file: stages/implementation/extra.md }", 1)
	_ = os.WriteFile(p, []byte(cfg), 0o644)

	globalBefore := mustRead(t, filepath.Join(h.WorkflowsDir(), "software-development", "stages", "implementation", "instructions.md"))
	local, err := h.LoadLocalWorkflow(repo, "software-development")
	if err != nil {
		t.Fatal(err)
	}
	g, _ := h.LoadGlobalWorkflow("software-development")
	e, err := workflow.Resolve(g, local)
	if err != nil {
		t.Fatal(err)
	}
	impl, _ := e.Stage("implementation")
	if !strings.HasSuffix(impl.Instructions, "Run `make lint` before finishing.\n") || e.Provenance["implementation.instructions"] != workflow.Local {
		t.Errorf("override not applied: %q", impl.Instructions)
	}
	if mustRead(t, filepath.Join(h.WorkflowsDir(), "software-development", "stages", "implementation", "instructions.md")) != globalBefore {
		t.Error("global file modified")
	}
	// An instructions file outside the workflow dir is rejected.
	_ = os.WriteFile(p, []byte(strings.Replace(cfg, "stages/implementation/extra.md", "../../../../etc/hosts", 1)), 0o644)
	if _, err := h.LoadLocalWorkflow(repo, "software-development"); err == nil {
		t.Error("path traversal accepted")
	}
}

func TestTicketTriageWorkflowShape(t *testing.T) {
	root := filepath.Join(tempDir(t), ".grimoire")
	h, _ := NewHome(root, config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	l, err := h.LoadGlobalWorkflow("ticket-triage")
	if err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil {
		t.Fatal(err)
	}
	var skills, outputs []string
	for _, s := range e.Stages {
		skills = append(skills, s.Skill)
		outputs = append(outputs, s.Outputs...)
	}
	if strings.Join(skills, ",") != "context,triage" || strings.Join(outputs, ",") != "context.md,triage.md" {
		t.Errorf("skills %v outputs %v", skills, outputs)
	}
	tri, ok := e.Stage("triage")
	if !ok || tri.Approval != workflow.ApprovalAfter || len(tri.DependsOn) != 1 || tri.DependsOn[0].Stage != "context" {
		t.Errorf("triage stage %+v", tri)
	}
	if len(e.Protocols) != 3 {
		t.Errorf("protocols %+v", e.Protocols)
	}
	// The wiki cache location is part of the contract (spec R3). The worktree
	// has no .grimoire/, so the path must be absolute (derived from the task
	// folder), never relative to the working directory.
	for _, id := range []string{"context", "triage"} {
		st, _ := e.Stage(id)
		for _, want := range []string{"<repo>/.grimoire/memory/wiki-index.md", "../../memory/wiki-index.md", "never relative to your working directory"} {
			if !strings.Contains(st.Instructions, want) {
				t.Errorf("%s instructions must contain %q", id, want)
			}
		}
	}
}
