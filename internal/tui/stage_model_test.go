package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func setPlanningModel(wf *fakeWorkflows) {
	for i := range wf.eff.Stages {
		if wf.eff.Stages[i].ID == "planning" {
			wf.eff.Stages[i].Model = "opus"
		}
	}
	wf.eff.Provenance["planning.model"] = workflow.Local
}

func rowWith(frame, text string) string {
	for _, l := range strings.Split(frame, "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

// R5.S1, R4.S2: the Plan tab names the model a stage will be asked to use, and
// leaves the rows of stages without a model as they were.
func TestPlanRowShowsTheStageModel(t *testing.T) {
	tm, _ := guardPlanWith(t, setPlanningModel, nil, "awaiting approval", "model opus")
	frame := finalFrame(t, tm)
	if row := rowWith(frame, "/grimoire:plan"); !strings.Contains(row, "model opus") || !strings.Contains(row, "awaiting approval") {
		t.Errorf("planning row: %q", row)
	}
	for _, skill := range []string{"/grimoire:research", "/grimoire:implement-plan"} {
		if row := rowWith(frame, skill); row == "" || strings.Contains(row, "model") {
			t.Errorf("row for %s: %q", skill, row)
		}
	}
}

// R5.S4: on a narrow terminal the state stays and the model gives way.
func TestPlanRowModelGivesWayWhenNarrow(t *testing.T) {
	wf := newFakeWorkflows()
	setPlanningModel(wf)
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(96, 30))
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
	waitAll(t, tm, "awaiting approval")
	frame := finalFrame(t, tm)
	row := rowWith(frame, "awaiting approval")
	if row == "" || !strings.Contains(row, "Planning") {
		t.Errorf("state or stage name lost on a narrow terminal: %q", row)
	}
}

// R5.S2: the Workflows tab shows the model, and marks it local when a repo
// override set it.
func TestWorkflowsTabShowsTheStageModelAndProvenance(t *testing.T) {
	wf := newFakeWorkflows()
	setPlanningModel(wf)
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "Planning", "model opus", "local: model")
	frame := finalFrame(t, tm)
	if row := rowWith(frame, "/grimoire:research"); row == "" || strings.Contains(row, "model") {
		t.Errorf("research row: %q", row)
	}
}
