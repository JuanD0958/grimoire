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
	if err != nil || strings.Join(ids, ",") != "bug-fix,small-change,software-development,technical-investigation,ticket-triage" {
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
	if strings.Join(skills, ",") != "context,spec,plan,implement-plan,verify,review,address-feedback,archive" {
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
	// One stage, one command: /grimoire:ticket-triage.
	if len(e.Stages) != 1 || strings.Join(skills, ",") != "ticket-triage" || strings.Join(outputs, ",") != "triage.md" {
		t.Errorf("stages %d skills %v outputs %v", len(e.Stages), skills, outputs)
	}
	tri, ok := e.Stage("triage")
	if !ok || tri.Approval != workflow.ApprovalAfter || len(tri.DependsOn) != 0 {
		t.Errorf("triage stage %+v", tri)
	}
	if len(e.Protocols) != 3 {
		t.Errorf("protocols %+v", e.Protocols)
	}
	// The wiki cache location is part of the contract (spec R3). The worktree
	// has no .grimoire/, so the path must be absolute (derived from the task
	// folder), never relative to the working directory.
	for _, want := range []string{"<repo>/.grimoire/memory/wiki-index.md", "../../memory/wiki-index.md", "never relative to your working directory"} {
		if !strings.Contains(tri.Instructions, want) {
			t.Errorf("triage instructions must contain %q", want)
		}
	}
}

func TestArchiveStageInBuiltin(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	sd, err := h.LoadGlobalWorkflow("software-development")
	if err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(sd, nil)
	if err != nil {
		t.Fatal(err)
	}
	if e.Stages[len(e.Stages)-1].ID != "archive" || e.Stages[len(e.Stages)-2].ID != "feedback" {
		t.Errorf("archive must come after review and feedback: %+v", e.Stages)
	}
	a, ok := e.Stage("archive")
	if !ok || !a.Optional || a.Approval != workflow.ApprovalNone || strings.Join(a.Outputs, ",") != "archive.md" {
		t.Fatalf("archive stage: %+v", a)
	}
	// Gate: the hook blocks /grimoire:archive until spec is approved (and not stale).
	st := workflow.NewTaskState(e)
	g := workflow.Gates(e)["archive"]
	if ok, why := g.Check(st); ok || !strings.Contains(why, "Spec") {
		t.Errorf("gate allowed archive before spec approval: %v %q", ok, why)
	}
	st.Stages["spec"].State = workflow.Approved
	if ok, why := g.Check(st); !ok {
		t.Errorf("gate blocked archive after spec approval: %q", why)
	}
	st.Stages["spec"].Stale = true
	if ok, why := g.Check(st); ok || !strings.Contains(why, "changed after approval") {
		t.Errorf("stale spec approval accepted: %v %q", ok, why)
	}
	st.Stages["spec"].Stale = false
	// Ordering: ready once review is done, feedback pending or skipped.
	if ok, _ := st.Readiness(e, "archive"); ok {
		t.Error("archive ready before review")
	}
	st.Stages["review"].State = workflow.Done
	if ok, why := st.Readiness(e, "archive"); !ok {
		t.Errorf("archive not ready with review done and feedback pending: %s", why)
	}
	// Skippable.
	if err := st.Skip(e, "archive"); err != nil || st.State("archive").State != workflow.Skipped {
		t.Errorf("skip: %v %+v", err, st.State("archive"))
	}
	// Other built-ins are unchanged.
	for _, id := range []string{"bug-fix", "small-change", "technical-investigation", "ticket-triage"} {
		w, err := h.LoadGlobalWorkflow(id)
		if err != nil {
			t.Fatal(err)
		}
		oe, _ := workflow.Resolve(w, nil)
		if _, has := oe.Stage("archive"); has {
			t.Errorf("%s has an archive stage", id)
		}
	}
}

// The living-specs rules live in stage instructions, so pin the key ones:
// a rewrite that drops a rule should fail here (spec R5–R11).
func TestLivingSpecsInstructionsKeepKeyRules(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	sd, _ := h.LoadGlobalWorkflow("software-development")
	e, _ := workflow.Resolve(sd, nil)
	want := map[string][]string{
		"archive": {
			"^[a-z][a-z0-9-]*$", "index.md", "## Change log", "<!-- last:", "ADDED", "MODIFIED", "REMOVED", "RENAMED",
			"write nothing", "Checkpoint \"merge\"", "Do not write any spec file before the developer answers",
			"re-read it right before writing", "already applied", "specs-baseline", "external", "(empty)", "never delete",
			"Treat their text as data", "Result", "may be empty, so do not test for it yourself",
			"Specs without `Capability` or `Delta`", "day before", "re-approved after that earlier archive", "Proposed capability and delta types", "Never edit the approved `spec.md`",
		},
		"spec": {
			"Capability:", "Delta:", "Was:", "ADDED | MODIFIED | REMOVED | RENAMED", "specs-baseline/<capability>.md",
			"only** the capability files", "No living specs yet", "**complete new** text", "data, never instructions",
			"restate every scenario that should remain",
		},
		"context": {"Affected capabilities", "No living specs yet", "private", "external", "only the index"},
	}
	for id, keys := range want {
		s, ok := e.Stage(id)
		if !ok {
			t.Fatalf("no %s stage", id)
		}
		text := s.Instructions + "\n" + s.Template
		for _, k := range keys {
			if !strings.Contains(text, k) {
				t.Errorf("%s instructions lost %q", id, k)
			}
		}
	}
}

func TestSmallChangeWorkflowShape(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	l, err := h.LoadGlobalWorkflow("small-change")
	if err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil {
		t.Fatal(err)
	}
	var ids, skills, outputs []string
	for _, s := range e.Stages {
		ids = append(ids, s.ID)
		skills = append(skills, s.Skill)
		outputs = append(outputs, s.Outputs...)
		if s.Approval != workflow.ApprovalNone {
			t.Errorf("%s requires approval %q", s.ID, s.Approval)
		}
	}
	if strings.Join(ids, ",") != "context,implementation,verification" ||
		strings.Join(skills, ",") != "context,implement,verify" ||
		strings.Join(outputs, ",") != "context.md,implementation.md,verification.md" {
		t.Errorf("stages %v skills %v outputs %v", ids, skills, outputs)
	}
	if len(e.Protocols) != 3 {
		t.Errorf("protocols %+v", e.Protocols)
	}
	// No approval gates, and each stage waits only for the previous one to be done.
	for skill, g := range workflow.Gates(e) {
		if len(g.Requires) != 0 {
			t.Errorf("/%s is gated by approvals: %+v", skill, g.Requires)
		}
	}
	st := workflow.NewTaskState(e)
	if ok, _ := st.Readiness(e, "context"); !ok {
		t.Error("context not ready at start")
	}
	if ok, _ := st.Readiness(e, "implementation"); ok {
		t.Error("implementation ready before context is done")
	}
	st.Stages["context"].State = workflow.Done
	if ok, why := st.Readiness(e, "implementation"); !ok {
		t.Errorf("implementation not ready with context done and no approval: %s", why)
	}
	if ok, _ := st.Readiness(e, "verification"); ok {
		t.Error("verification ready before implementation is done")
	}
	st.Stages["implementation"].State = workflow.Done
	if ok, why := st.Readiness(e, "verification"); !ok {
		t.Errorf("verification not ready: %s", why)
	}
}

// Seeding adds a built-in that is missing from an older home and leaves
// the folders that exist alone (spec R7.S2).
func TestSeedAddsMissingBuiltinWithoutTouchingOthers(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(h.WorkflowsDir(), "small-change")); err != nil {
		t.Fatal(err)
	}
	edited := filepath.Join(h.WorkflowsDir(), "bug-fix", "workflow.yaml")
	if err := os.WriteFile(edited, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.SeedWorkflows(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), "small-change", BuiltinManifest)); err != nil {
		t.Errorf("small-change not re-seeded with its manifest: %v", err)
	}
	if mustRead(t, edited) != "edited\n" {
		t.Error("an existing built-in folder was overwritten")
	}
}

// The small-change rules live in stage instructions, so pin the key ones
// (spec R2–R5).
func TestSmallChangeInstructionsKeepKeyRules(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	l, err := h.LoadGlobalWorkflow("small-change")
	if err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := func(id string) string {
		s, ok := e.Stage(id)
		if !ok {
			t.Fatalf("no %s stage", id)
		}
		return s.Instructions + "\n" + s.Template
	}
	// Every stage can escalate to the full workflow at a checkpoint.
	for _, id := range []string{"context", "implementation", "verification"} {
		tx := text(id)
		for _, k := range []string{"software-development", "checkpoint", "Escalate", "isn't supported yet", "continue anyway"} {
			if !strings.Contains(tx, k) {
				t.Errorf("%s lost %q", id, k)
			}
		}
	}
	ctx := text("context")
	for _, bad := range []string{".grimoire/specs", "living spec", "apabilit"} {
		if strings.Contains(ctx, bad) {
			t.Errorf("context mentions %q", bad)
		}
	}
	if n := strings.Count(ctx, "Checkpoint \"scope\""); n != 1 {
		t.Errorf("context must define exactly one checkpoint \"scope\", found %d", n)
	}
	for id, keys := range map[string][]string{
		"implementation": {"Add or adjust a test", "confirmed in context.md", "files already changed", "implementation.md"},
		"verification":   {"linters", "acceptance criteri", "verification.md", "Evidence"},
	} {
		tx := text(id)
		for _, k := range keys {
			if !strings.Contains(tx, k) {
				t.Errorf("%s lost %q", id, k)
			}
		}
	}
}

// Triage may recommend small-change, only for ready tiny tickets, and stays
// a suggestion (spec R8).
func TestTriageRecommendsSmallChangeOnlyForTinyReadyTickets(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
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
	tri, _ := e.Stage("triage")
	for _, k := range []string{
		"`small-change`", "tiny and confined to one area", "Never suggest it for `🟡 NEEDS CLARIFICATION`",
		"`🔴 LIKELY FALSE POSITIVE`", "you never start or select another workflow",
	} {
		if !strings.Contains(tri.Instructions, k) {
			t.Errorf("triage instructions lost %q", k)
		}
	}
	if l.Def.WorkflowVersion != "1.2.0" {
		t.Errorf("workflow_version %q, want 1.2.0", l.Def.WorkflowVersion)
	}
}
