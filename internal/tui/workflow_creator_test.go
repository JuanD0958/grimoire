package tui_test

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func creatorModel(t *testing.T, wf *fakeWorkflows) (*teatest.TestModel, *fakeCreator, *fakeSessions) {
	t.Helper()
	fs := newFakeSessions()
	cr := &fakeCreator{tasks: fakeTasks{fs}}
	tm := teatest.NewTestModel(t, newModelWFC(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf, cr), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	return tm, cr, fs
}

func creatorListFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global},
		{ID: "broken", Name: "Broken", Source: workflow.Global, Custom: true, Err: errors.New("bad yaml")},
		{ID: "my-flow", Name: "My flow", Source: workflow.Global, Custom: true},
		{ID: "repo-only", Name: "Repo only", Source: workflow.Local},
		{ID: "shadowed", Name: "Shadowed", Source: workflow.Local, Overridden: true, Custom: true},
		{ID: workflow.CreatorID, Name: "Workflow creator", Source: workflow.Protected},
	}
	return wf
}

// R1.S1: n starts a creator session in create mode.
func TestWorkflowsNewStartsCreator(t *testing.T) {
	tm, cr, fs := creatorModel(t, creatorListFake())
	waitAll(t, tm, "bug-fix", "n new workflow")
	tm.Type("n")
	waitFor(t, tm, "TERM")
	_ = finalFrame(t, tm)
	reqs := cr.requests()
	if len(reqs) != 1 || reqs[0].Mode != workflow.CreatorCreate || reqs[0].Workflow != "" {
		t.Fatalf("requests %+v", reqs)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.tasks) == 0 || fs.tasks[len(fs.tasks)-1].Title != "New workflow" {
		t.Errorf("tasks %+v", fs.tasks)
	}
}

// R1.S3: a failure shows a notice and opens nothing.
func TestWorkflowsNewFailure(t *testing.T) {
	tm, cr, fs := creatorModel(t, creatorListFake())
	waitAll(t, tm, "bug-fix")
	fs.mu.Lock()
	tasksBefore, viewsBefore := len(fs.tasks), len(fs.views)
	fs.mu.Unlock()
	cr.mu.Lock()
	cr.err = errors.New("worktree: boom")
	cr.mu.Unlock()
	tm.Type("n")
	waitAll(t, tm, "worktree: boom")
	_ = finalFrame(t, tm)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.tasks) != tasksBefore || len(fs.views) != viewsBefore {
		t.Errorf("a task or session was created: tasks %d→%d, sessions %d→%d", tasksBefore, len(fs.tasks), viewsBefore, len(fs.views))
	}
}

// R2.S1, R2.S5: e on a custom row starts edit mode, also for an invalid one.
func TestWorkflowsEditCustom(t *testing.T) {
	for name, down := range map[string]string{"custom": "jj", "invalid custom": "j"} {
		id := map[string]string{"custom": "my-flow", "invalid custom": "broken"}[name]
		t.Run(name, func(t *testing.T) {
			tm, cr, fs := creatorModel(t, creatorListFake())
			waitAll(t, tm, "bug-fix")
			tm.Type(down)
			waitAll(t, tm, "· e edit")
			tm.Type("e")
			waitFor(t, tm, "TERM")
			_ = finalFrame(t, tm)
			reqs := cr.requests()
			if len(reqs) != 1 || reqs[0].Mode != workflow.CreatorEdit || reqs[0].Workflow != id {
				t.Fatalf("requests %+v", reqs)
			}
			fs.mu.Lock()
			defer fs.mu.Unlock()
			if got := fs.tasks[len(fs.tasks)-1].Title; got != "Edit workflow: "+id {
				t.Errorf("title %q", got)
			}
		})
	}
}

// R2.S2-S4, R5.S2: e is refused with a reason on every other row, and the hint hides it.
func TestWorkflowsEditRefused(t *testing.T) {
	cases := []struct {
		name, keys, want string
	}{
		{"built-in", "", "bug-fix is a built-in: it can't be edited"},
		{"local", "jjj", "repo-only is defined in this repository"},
		{"overridden", "jjjj", "shadowed is overridden in this repository"},
		{"protected", "jjjjj", "workflow-creator is a protected built-in: it can't be edited"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tm, cr, _ := creatorModel(t, creatorListFake())
			waitAll(t, tm, "bug-fix")
			if c.keys != "" {
				tm.Type(c.keys)
			}
			tm.Type("e")
			waitAll(t, tm, c.want)
			frame := finalFrame(t, tm)
			if strings.Contains(frame, "· e edit") {
				t.Errorf("hint offers e on a %s row:\n%s", c.name, frame)
			}
			if reqs := cr.requests(); len(reqs) != 0 {
				t.Errorf("requests %+v", reqs)
			}
		})
	}
}

// R2.S6: e on an empty list does nothing.
func TestWorkflowsEditEmptyList(t *testing.T) {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{}
	tm, cr, _ := creatorModel(t, wf)
	waitAll(t, tm, "n new workflow")
	tm.Type("e")
	_ = finalFrame(t, tm)
	if reqs := cr.requests(); len(reqs) != 0 {
		t.Errorf("requests %+v", reqs)
	}
}

// R1.S4: with focus on the stages, n and e keep their global meaning.
func TestWorkflowsKeysNotInWorkspaceFocus(t *testing.T) {
	tm, cr, _ := creatorModel(t, creatorListFake())
	waitAll(t, tm, "bug-fix")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // focus the stages
	tm.Type("n")
	waitAll(t, tm, "New manual task")
	_ = finalFrame(t, tm)
	if reqs := cr.requests(); len(reqs) != 0 {
		t.Errorf("requests %+v", reqs)
	}
}

// Without a creator the keys keep their old meaning and the hint is unchanged.
func TestWorkflowsKeysWithoutCreator(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWFC(registered(), fs, newFakeTickets(), &fakeIntegrations{}, creatorListFake(), nil), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "bug-fix", "o override for this repo")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "n new workflow") {
		t.Errorf("hint offers n without a creator:\n%s", frame)
	}
}

// R7.S4, R7.S6: the Plan tab shows the install summary on approval, and an install error.
func TestPlanApproveShowsInstallNotice(t *testing.T) {
	for _, c := range []struct {
		name, notice string
		err          error
		want         string
	}{
		{"summary", "my-flow installed as version 1.0.0", nil, "my-flow installed as version 1.0.0"},
		{"error", "", errors.New("draft rejected: workflow.yaml: missing"), "draft rejected: workflow.yaml: missing"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := newFakeSessions()
			wf := newFakeWorkflows()
			wf.approveNotice, wf.approveErr = c.notice, c.err
			tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
			waitFor(t, tm, "ESM-123")
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
			waitFor(t, tm, "Start ESM-123")
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
			waitFor(t, tm, "TERM")
			wf.mu.Lock()
			st := wf.st("ESM-123")
			st.OnSkillPrompt(wf.eff, "research")
			st.OnArtifact(wf.eff, "research.md", "a")
			st.OnSkillPrompt(wf.eff, "plan")
			st.OnArtifact(wf.eff, "plan.md", "b")
			wf.mu.Unlock()
			tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
			tm.Type("P")
			waitFor(t, tm, "awaiting approval")
			tm.Type("a")
			waitAll(t, tm, c.want)
			_ = finalFrame(t, tm)
		})
	}
}

// R5.S3: the help overlay describes n and e on the Workflows tab.
func TestHelpMentionsCreatorKeys(t *testing.T) {
	tm, _, _ := creatorModel(t, creatorListFake())
	waitAll(t, tm, "bug-fix")
	tm.Type("?")
	waitAll(t, tm, "Keys · Workflows tab", "new workflow", "edit a custom workflow", "override a workflow")
	_ = finalFrame(t, tm)
}

// R1.S2: n does not need a row.
func TestWorkflowsNewWithEmptyList(t *testing.T) {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{}
	tm, cr, _ := creatorModel(t, wf)
	waitAll(t, tm, "n new workflow")
	tm.Type("n")
	waitFor(t, tm, "TERM")
	_ = finalFrame(t, tm)
	if reqs := cr.requests(); len(reqs) != 1 || reqs[0].Mode != workflow.CreatorCreate {
		t.Errorf("requests %+v", reqs)
	}
}

// R1.S4: with a modal open, n does not start a creator.
func TestWorkflowsNewIgnoredInModal(t *testing.T) {
	tm, cr, _ := creatorModel(t, creatorListFake())
	waitAll(t, tm, "bug-fix")
	tm.Type("?")
	waitAll(t, tm, "Keys · Workflows tab", "Keys · Global")
	tm.Type("n")
	_ = finalFrame(t, tm)
	if reqs := cr.requests(); len(reqs) != 0 {
		t.Errorf("requests %+v", reqs)
	}
}

// creatorPlanFake is a fake whose workflow is the creator, with its install
// stage awaiting approval for task ESM-123.
func creatorPlanFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	e, err := workflow.Resolve(&workflow.Loaded{Def: workflow.Def{ID: workflow.CreatorID, Name: "Workflow creator"}, Stages: []workflow.Stage{
		{ID: "intent", Name: "Intent", Skill: "intent", Outputs: []string{"intent.md"}},
		{ID: "install", Name: "Install", Skill: "install", Outputs: []string{"install.md"}, Approval: workflow.ApprovalAfter},
	}}, nil)
	if err != nil {
		panic(err)
	}
	wf.eff = e
	st := wf.st("ESM-123")
	st.OnSkillPrompt(e, "install")
	st.OnArtifact(e, "install.md", "a")
	return wf
}

func openPlanTab(t *testing.T, wf *fakeWorkflows) *teatest.TestModel {
	t.Helper()
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Start ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Type("P")
	return tm
}

// R7.S13: the Plan tab shows Grimoire's review of the draft, and approving quotes its hash.
func TestPlanShowsDraftReviewAndApprovesItsHash(t *testing.T) {
	wf := creatorPlanFake()
	wf.review = workflows.DraftReview{
		Mode: workflow.CreatorEdit, ID: "rev-flow", Hash: "0123456789abcdef", Replaces: "1.0.2",
		Stages:   []string{"alpha", "beta"},
		Warnings: []workflow.Finding{{Rule: "no-human-gate", Severity: workflow.SeverityWarning, Message: "no approval or checkpoint"}},
	}
	wf.approveNotice = "rev-flow installed as version 1.0.3"
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "Draft review", "rev-flow", "replaces version 1.0.2", "alpha, beta", "0123456789ab", "1 warning(s)", "no-human-gate")
	tm.Type("a")
	waitAll(t, tm, "rev-flow installed as version 1.0.3")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approveOpts) != 1 || wf.approveOpts[0].DraftHash != "0123456789abcdef" {
		t.Errorf("approve options %+v", wf.approveOpts)
	}
}

// A draft that can't be installed has no hash: the key explains and approves nothing.
func TestPlanDraftWithProblemsIsNotApproved(t *testing.T) {
	wf := creatorPlanFake()
	wf.review = workflows.DraftReview{Mode: workflow.CreatorCreate, ID: "taken", Problems: []string{"a workflow with this id is already installed: \"taken\""}}
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "Draft review", "already installed")
	tm.Type("a")
	waitAll(t, tm, "The draft can't be installed yet")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approved) != 0 {
		t.Errorf("approved %v", wf.approved)
	}
}

// R2-3: a refused approval (the draft changed after it was shown) reloads the
// review, and the next `a` quotes the new hash.
func TestPlanStaleReviewIsRefreshedAfterARefusal(t *testing.T) {
	wf := creatorPlanFake()
	wf.review = workflows.DraftReview{Mode: workflow.CreatorCreate, ID: "rev-flow", Hash: "aaaaaaaaaaaa1111", Stages: []string{"alpha"}}
	next := workflows.DraftReview{Mode: workflow.CreatorCreate, ID: "rev-flow", Hash: "bbbbbbbbbbbb2222", Stages: []string{"alpha", "beta"}}
	wf.staleOnce = &next
	wf.approveNotice = "rev-flow installed as version 1.0.0"
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "Draft review", "aaaaaaaaaaaa")
	tm.Type("a")
	waitAll(t, tm, "bbbbbbbbbbbb") // the refusal reloaded the review (only changed cells are streamed)
	tm.Type("a")
	waitAll(t, tm, "rev-flow installed as version 1.0.0")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approveOpts) != 2 || wf.approveOpts[0].DraftHash != "aaaaaaaaaaaa1111" || wf.approveOpts[1].DraftHash != "bbbbbbbbbbbb2222" {
		t.Errorf("approve options %+v", wf.approveOpts)
	}
}
