package tui_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

func audited(total int, band string, due bool, why string) *workflows.AuditStatus {
	return &workflows.AuditStatus{
		Kind: workflow.AuditCustom, Total: total, Band: band, Date: "2026-12-30T10:00:00Z", RubricVersion: 1, Model: "some-model",
		Due: due, Why: why,
		Dimensions: []workflows.AuditDimensionReview{
			{ID: "currency", Name: "Runtime and model currency", Weight: 10, Level: 25, Band: "Poor", Reason: "old workarounds remain"},
			{ID: "inputs", Name: "Inputs", Weight: 10, Level: 75, Band: "Needs work", Reason: "inputs declared, no fallback"},
			{ID: "goal", Name: "Goal and scope clarity", Weight: 15, Level: 100, Band: "Pass", Reason: "clear"},
		},
		Findings: []workflow.AuditFinding{
			{Rule: "CUR-1", Severity: workflow.SeverityError, Stage: "spec", Dimension: "currency", Message: "shouting and forced steps"},
			{Rule: "INP-2", Severity: workflow.SeverityWarning, Dimension: "inputs", Message: "no fallback when an input is missing"},
		},
	}
}

func auditorListFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global},
		{ID: "broken", Name: "Broken", Source: workflow.Global, Custom: true, Err: errors.New("bad yaml")},
		{ID: "fresh-flow", Name: "Fresh flow", Source: workflow.Global, Custom: true, Audit: audited(86, "Acceptable", false, "")},
		{ID: "my-flow", Name: "My flow", Source: workflow.Global, Custom: true, Audit: audited(66, "Needs work", true, "audited against rubric v1; the current rubric is v2")},
		{ID: "repo-only", Name: "Repo only", Source: workflow.Local},
		{ID: "shadowed", Name: "Shadowed", Source: workflow.Local, Overridden: true, Custom: true},
		{ID: workflow.AuditorID, Name: "Workflow auditor", Source: workflow.Protected},
		{ID: workflow.CreatorID, Name: "Workflow creator", Source: workflow.Protected},
	}
	return wf
}

func auditorModel(t *testing.T, wf *fakeWorkflows) (*teatest.TestModel, *fakeAuditor, *fakeSessions) {
	t.Helper()
	fs := newFakeSessions()
	au := &fakeAuditor{tasks: fakeTasks{fs}}
	m := tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: fs, Tasks: fakeTasks{fs}, Tickets: newFakeTickets(), Integrations: &fakeIntegrations{},
		Workflows: wf, Creator: &fakeCreator{tasks: fakeTasks{fs}}, Auditor: au,
		SkillPreview: func(e workflow.Effective, st workflow.Stage) string { return "SKILL " + st.Skill },
		Cwd:          "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥"})
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	return tm, au, fs
}

// R6.S1, R6.S2: a starts an audit on a custom row and on a built-in row.
func TestWorkflowsAuditStarts(t *testing.T) {
	for id, down := range map[string]string{"bug-fix": "", "my-flow": "jjj"} {
		t.Run(id, func(t *testing.T) {
			tm, au, fs := auditorModel(t, auditorListFake())
			waitAll(t, tm, "bug-fix")
			if down != "" {
				tm.Type(down)
			}
			tm.Type("a")
			waitFor(t, tm, "TERM")
			_ = finalFrame(t, tm)
			if got := au.started(); len(got) != 1 || got[0] != id {
				t.Fatalf("started %v", got)
			}
			fs.mu.Lock()
			defer fs.mu.Unlock()
			if title := fs.tasks[len(fs.tasks)-1].Title; title != "Audit workflow: "+id {
				t.Errorf("title %q", title)
			}
		})
	}
}

// R14.S1: the hint line offers the key on a global row.
func TestWorkflowsAuditHintOnGlobalRow(t *testing.T) {
	tm, _, _ := auditorModel(t, auditorListFake())
	waitAll(t, tm, "bug-fix")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "· a audit") {
		t.Errorf("no audit hint:\n%s", frame)
	}
}

// R6.S3-R6.S5, R14.S2: refused with a reason, and the hint hides the key.
func TestWorkflowsAuditRefused(t *testing.T) {
	cases := []struct{ name, keys, want string }{
		{"invalid", "j", "broken has errors"},
		{"local", "jjjj", "repo-only is defined in this repository"},
		{"overridden", "jjjjj", "shadowed is overridden in this repository"},
		{"auditor", "jjjjjj", "workflow-auditor is a protected built-in"},
		{"creator", "jjjjjjj", "workflow-creator is a protected built-in"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tm, au, _ := auditorModel(t, auditorListFake())
			waitAll(t, tm, "bug-fix")
			tm.Type(c.keys)
			tm.Type("a")
			waitAll(t, tm, c.want)
			frame := finalFrame(t, tm)
			if strings.Contains(frame, "· a audit") {
				t.Errorf("the hint offers a on a %s row:\n%s", c.name, frame)
			}
			if got := au.started(); len(got) != 0 {
				t.Errorf("started %v", got)
			}
		})
	}
}

// R6.S6: empty list does nothing; the protocols row says why.
func TestWorkflowsAuditEmptyAndProtocols(t *testing.T) {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{}
	tm, au, _ := auditorModel(t, wf)
	waitAll(t, tm, "n new workflow")
	tm.Type("a")
	_ = finalFrame(t, tm)
	if got := au.started(); len(got) != 0 {
		t.Errorf("started %v", got)
	}

	wf2 := auditorListFake()
	wf2.updates = nil
	wf2.updates = append(wf2.updates, protocolsUpdate())
	tm, au, _ = auditorModel(t, wf2)
	waitAll(t, tm, "shared protocols")
	tm.Type("jjjjjjjj") // past the eight workflows, onto the protocols row
	tm.Type("a")
	waitAll(t, tm, "shared protocols are audited together with the workflows that use them")
	_ = finalFrame(t, tm)
	if got := au.started(); len(got) != 0 {
		t.Errorf("started %v", got)
	}
}

// R6.S7: with focus on the stages, the key does not start an audit.
func TestWorkflowsAuditNotInWorkspaceFocus(t *testing.T) {
	tm, au, _ := auditorModel(t, auditorListFake())
	waitAll(t, tm, "bug-fix")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("a")
	_ = finalFrame(t, tm)
	if got := au.started(); len(got) != 0 {
		t.Errorf("started %v", got)
	}
}

// R6.S7: with a modal open the key does not start an audit.
func TestWorkflowsAuditIgnoredInModal(t *testing.T) {
	tm, au, _ := auditorModel(t, auditorListFake())
	waitAll(t, tm, "bug-fix")
	tm.Type("?")
	waitAll(t, tm, "Keys · Workflows tab")
	tm.Type("a")
	_ = finalFrame(t, tm)
	if got := au.started(); len(got) != 0 {
		t.Errorf("started %v", got)
	}
}

// R6.S8: a failure shows a notice and opens nothing.
func TestWorkflowsAuditFailure(t *testing.T) {
	tm, au, fs := auditorModel(t, auditorListFake())
	waitAll(t, tm, "bug-fix")
	fs.mu.Lock()
	tasksBefore, viewsBefore := len(fs.tasks), len(fs.views)
	fs.mu.Unlock()
	au.mu.Lock()
	au.err = errors.New("worktree: boom")
	au.mu.Unlock()
	tm.Type("a")
	waitAll(t, tm, "worktree: boom")
	_ = finalFrame(t, tm)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.tasks) != tasksBefore || len(fs.views) != viewsBefore {
		t.Errorf("a task or session was created")
	}
}

// Without an auditor the key and the hint do not exist.
func TestWorkflowsAuditKeyWithoutAuditor(t *testing.T) {
	tm, _, _ := creatorModel(t, creatorListFake())
	waitAll(t, tm, "bug-fix")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "a audit") || strings.Contains(frame, "never audited") {
		t.Errorf("audit text without an auditor:\n%s", frame)
	}
}

// R14.S1: the help overlay describes the key.
func TestHelpMentionsAuditKey(t *testing.T) {
	tm, _, _ := auditorModel(t, auditorListFake())
	waitAll(t, tm, "bug-fix")
	tm.Type("?")
	waitAll(t, tm, "Keys · Workflows tab", "audit the selected workflow against the rubric")
	_ = finalFrame(t, tm)
}

// R12.S1-S6, R12.S8: tags, pane lines and the golden.
func TestWorkflowsTabAuditGolden(t *testing.T) {
	tm, _, _ := auditorModel(t, auditorListFake())
	waitAll(t, tm, "score: 86", "score: 66", "(outdated)")
	tm.Type("jjj") // my-flow
	waitAll(t, tm, "Needs work · 2026-12-30 · rubric v1 · model some-model", "dimensions, worst first",
		"✗ Poor", "currency", "✓ Pass", "findings, most important first (2)", "CUR-1", "spec·currency", "shouting and forced steps",
		"outdated: audited against rubric v1; the current rubric is v2 · audit again to rescore")
	frame := finalFrame(t, tm)
	if strings.Count(frame, "outdated") < 2 {
		t.Errorf("the tag and the pane both say it:\n%s", frame)
	}
	if strings.Contains(frame, "re-audit due") || strings.Contains(frame, "audited 86") {
		t.Errorf("old wording:\n%s", frame)
	}
	for _, line := range strings.Split(frame, "\n") { // S6: no tag on protected rows
		if i := strings.Index(line, "workflow-auditor "); i >= 0 {
			row, _, _ := strings.Cut(line[i:], "│")
			if strings.Contains(row, "audited") {
				t.Errorf("protected row has an audit tag: %q", row)
			}
		}
	}
	assertFrame(t, frame, 160, 44)
	golden.RequireEqual(t, []byte(frame))
}

// R12.S4: a global workflow with no record says so, and names the key.
func TestWorkflowsTabNeverAudited(t *testing.T) {
	tm, _, _ := auditorModel(t, auditorListFake())
	waitAll(t, tm, "never audited · a audits it against the rubric")
	_ = finalFrame(t, tm)
}

func auditPlanFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	e, err := workflow.Resolve(&workflow.Loaded{Def: workflow.Def{ID: workflow.AuditorID, Name: "Workflow auditor"}, Stages: []workflow.Stage{
		{ID: "scope", Name: "Scope", Skill: "scope", Outputs: []string{"scope.md"}},
		{ID: "accept", Name: "Accept", Skill: "accept", Outputs: []string{"accept.md"}, Approval: workflow.ApprovalAfter},
	}}, nil)
	if err != nil {
		panic(err)
	}
	wf.eff = e
	st := wf.st("ESM-123")
	st.OnSkillPrompt(e, "accept")
	st.OnArtifact(e, "accept.md", "a")
	return wf
}

// R8.S9: the Plan tab shows Grimoire's review of the audit, and approving quotes its hash.
func TestPlanShowsAuditReviewAndApprovesItsHash(t *testing.T) {
	wf := auditPlanFake()
	wf.auditReview = workflows.AuditReview{
		ID: "my-flow", Kind: workflow.AuditBuiltin, Hash: "sha256:0123456789abcdef", Total: 70, Band: "Needs work", Model: "some-model",
		Dimensions:    []workflows.AuditDimensionReview{{ID: "goal", Band: "Pass", Level: 100, Weight: 15}, {ID: "currency", Band: "Poor", Level: 25, Weight: 10}},
		FindingErrors: 1, FindingWarnings: 2, HasProposal: true, Replaces: "1.2.0",
		Findings: []workflow.AuditFinding{
			{Rule: "CUR-1", Severity: workflow.SeverityError, Stage: "spec", Dimension: "currency", Message: "shouting and forced steps"},
			{Rule: "INP-2", Severity: workflow.SeverityWarning, Dimension: "inputs", Message: "no fallback"},
		},
		Diff:         "--- a/stages/one/instructions.md\n+++ b/stages/one/instructions.md\n@@ -1 +1,2 @@\n old line\n+new line\n",
		LintWarnings: []workflow.Finding{{Rule: "short-instructions", Severity: workflow.SeverityWarning, Message: "too short"}},
	}
	wf.approveNotice = "my-flow audited: 70 (Needs work)"
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "Audit review", "my-flow", "score: 70", "Needs work · model reported: some-model", "dimensions, worst first", "✗ Poor", "findings, most important first (1 error, 2 warning)", "CUR-1", "spec·currency",
		"makes a custom copy of the built-in my-flow", "stops receiving built-in", "short-instructions", "+new line", "sha256:01234")
	tm.Type("a")
	waitAll(t, tm, "my-flow audited: 70 (Needs work)")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approveOpts) != 1 || wf.approveOpts[0].DraftHash != "sha256:0123456789abcdef" {
		t.Errorf("approve options %+v", wf.approveOpts)
	}
}

// R8.S3 (screen): an audit with problems has no hash: the key explains and approves nothing.
func TestPlanAuditWithProblemsIsNotApproved(t *testing.T) {
	wf := auditPlanFake()
	wf.auditReview = workflows.AuditReview{ID: "my-flow", Kind: workflow.AuditCustom, Problems: []string{"the workflow changed since the audit started: run a new audit"}}
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "Audit review", "changed since the audit started")
	tm.Type("a")
	waitAll(t, tm, "The audit can't be accepted yet")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approved) != 0 {
		t.Errorf("approved %v", wf.approved)
	}
}

func auditorPlanModel(t *testing.T, wf *fakeWorkflows) (*teatest.TestModel, *fakeAuditor, *fakeSessions) {
	t.Helper()
	fs := newFakeSessions()
	au := &fakeAuditor{tasks: fakeTasks{fs}}
	m := tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: fs, Tasks: fakeTasks{fs}, Tickets: newFakeTickets(), Integrations: &fakeIntegrations{},
		Workflows: wf, Auditor: au,
		SkillPreview: func(e workflow.Effective, st workflow.Stage) string { return "SKILL " + st.Skill },
		Cwd:          "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥"})
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Start ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Type("P")
	return tm, au, fs
}

func approvableAudit() *fakeWorkflows {
	wf := auditPlanFake()
	wf.auditReview = workflows.AuditReview{ID: "my-flow", Kind: workflow.AuditCustom, Mode: workflow.AuditModeAudit, Hash: "sha256:0123456789abcdef", Total: 58, Band: "Needs work", HasProposal: true, Replaces: "1.0.0"}
	wf.approveNotice = "my-flow audited: 58 (Needs work) · my-flow installed as version 1.0.1"
	return wf
}

// After an audit installed an edit, the Plan tab offers a re-score; y starts it
// and its first stage is typed into the new session without a key from the developer.
func TestPlanOffersARescoreAndStartsItOnY(t *testing.T) {
	wf := approvableAudit()
	wf.approveOffer = "my-flow"
	tm, au, fs := auditorPlanModel(t, wf)
	waitAll(t, tm, "Audit review", "awaiting approval")
	tm.Type("a")
	waitAll(t, tm, "my-flow audited: 58", "Re-audit my-flow now to score the new version?", "y confirm")
	tm.Type("y")
	waitFor(t, tm, "TERM")
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		fs.mu.Lock()
		typed := append([]string(nil), fs.typedTexts...)
		fs.mu.Unlock()
		if len(typed) > 0 {
			if typed[len(typed)-1] != "/grimoire:scope" {
				t.Fatalf("typed %v", typed)
			}
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = finalFrame(t, tm)
	if got := au.rescoreStarted(); len(got) != 1 || got[0] != "my-flow" {
		t.Fatalf("rescored %v", got)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.typedTexts) != 1 || fs.typedTexts[0] != "/grimoire:scope" {
		t.Errorf("typed %v", fs.typedTexts)
	}
	if title := fs.tasks[len(fs.tasks)-1].Title; title != "Re-score workflow: my-flow" {
		t.Errorf("title %q", title)
	}
}

// Any other key declines the offer: nothing starts.
func TestPlanRescoreOfferCanBeDeclined(t *testing.T) {
	wf := approvableAudit()
	wf.approveOffer = "my-flow"
	tm, au, _ := auditorPlanModel(t, wf)
	waitAll(t, tm, "Audit review", "awaiting approval")
	tm.Type("a")
	waitAll(t, tm, "Re-audit my-flow now")
	tm.Type("n")
	_ = finalFrame(t, tm)
	if got := au.rescoreStarted(); len(got) != 0 {
		t.Errorf("rescored %v", got)
	}
}

// No install, no offer.
func TestPlanNoRescoreOfferWithoutAnInstall(t *testing.T) {
	wf := approvableAudit()
	tm, au, _ := auditorPlanModel(t, wf)
	waitAll(t, tm, "Audit review", "awaiting approval")
	tm.Type("a")
	waitAll(t, tm, "my-flow audited: 58")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Re-audit my-flow now") {
		t.Errorf("offer without an install:\n%s", frame)
	}
	if got := au.rescoreStarted(); len(got) != 0 {
		t.Errorf("rescored %v", got)
	}
}

// The pane shows the previous score and that a re-score was not reviewed.
func TestWorkflowsPaneShowsAutoScoredAndPrevious(t *testing.T) {
	wf := auditorListFake()
	prev := 58
	for i := range wf.list {
		if wf.list[i].ID == "my-flow" {
			wf.list[i].Audit.Previous, wf.list[i].Audit.Unreviewed = &prev, true
		}
	}
	tm, _, _ := auditorModel(t, wf)
	waitAll(t, tm, "bug-fix")
	tm.Type("jjj")
	waitAll(t, tm, "Needs work · was 58 · auto-scored")
	_ = finalFrame(t, tm)
}
