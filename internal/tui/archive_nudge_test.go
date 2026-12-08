package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// newFakeWorkflowsWithArchive is a spec → review → archive workflow.
func newFakeWorkflowsWithArchive() *fakeWorkflows {
	e, err := workflow.Resolve(&workflow.Loaded{Def: workflow.Def{ID: "software-development", Name: "Software Development"}, Stages: []workflow.Stage{
		{ID: "spec", Name: "Spec", Skill: "spec", Outputs: []string{"spec.md"}, Approval: workflow.ApprovalAfter},
		{ID: "review", Name: "Review", Skill: "review", Outputs: []string{"review.md"}},
		{ID: "archive", Name: "Archive specs", Skill: "archive", Outputs: []string{"archive.md"}, Optional: true,
			DependsOn: []workflow.Dependency{{Stage: "spec", Requires: workflow.RequiresApproved}, {Stage: "review"}}},
	}}, nil)
	if err != nil {
		panic(err)
	}
	return &fakeWorkflows{eff: e, state: map[string]*workflow.TaskState{}}
}

func (f *fakeWorkflows) set(key string, spec, review, archive workflow.StageState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.st(key)
	st.Stages["spec"].State, st.Stages["review"].State, st.Stages["archive"].State = spec, review, archive
}

func TestPlanTabShowsArchiveNudge(t *testing.T) {
	wf := newFakeWorkflowsWithArchive()
	wf.set("LOCAL-1", workflow.Approved, workflow.Done, workflow.Pending)
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj")
	tm.Type("P")
	waitAll(t, tm, "Living specs not updated (archive pending)", "Archive specs")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 140, 44)
}

func TestPlanTabNoNudgeWhenArchiveDone(t *testing.T) {
	wf := newFakeWorkflowsWithArchive()
	wf.set("LOCAL-1", workflow.Approved, workflow.Done, workflow.Done)
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj")
	tm.Type("P")
	waitAll(t, tm, "Archive specs")
	if frame := finalFrame(t, tm); strings.Contains(frame, "Living specs not updated") {
		t.Errorf("unexpected nudge:\n%s", frame)
	}
}

func TestFinishDialogShowsArchiveNudgeAndDoesNotBlock(t *testing.T) {
	fs := newFakeSessions()
	wf := newFakeWorkflowsWithArchive()
	wf.set("LOCAL-1", workflow.Approved, workflow.Done, workflow.Skipped)
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(100, 30))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj")
	tm.Type("d")
	waitAll(t, tm, "Finish LOCAL-1", "Living specs not updated (archive skipped)")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "LOCAL-1: marked done")
	_ = finalFrame(t, tm)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.finished) != 1 {
		t.Errorf("finish was blocked: %+v", fs.finished)
	}
}

func TestFinishDialogNoNudgeWithoutArchiveStage(t *testing.T) {
	tm := teatest.NewTestModel(t, newModelWith(registered(), newFakeSessions()), teatest.WithInitialTermSize(100, 30))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj")
	tm.Type("d")
	waitFor(t, tm, "Finish LOCAL-1")
	if frame := finalFrame(t, tm); strings.Contains(frame, "Living specs not updated") {
		t.Errorf("unexpected nudge:\n%s", frame)
	}
}

// Opening the finish dialog must not touch a task that has no workflow state
// yet (ForTask would initialize and save task.yaml for it).
func TestFinishDialogSkipsWorkflowLookupWithoutState(t *testing.T) {
	fs := newFakeSessions()
	fs.noWorkflowState = map[string]bool{"LOCAL-1": true}
	wf := newFakeWorkflowsWithArchive()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(100, 30))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj")
	// Let the Plan tab load the selected task first, so its own ForTask call
	// can't land between the snapshot and the finish dialog.
	tm.Type("P")
	waitFor(t, tm, "Archive specs")
	wf.mu.Lock()
	before := wf.forTaskCalls
	wf.mu.Unlock()
	tm.Type("d")
	waitFor(t, tm, "Finish LOCAL-1")
	if frame := finalFrame(t, tm); strings.Contains(frame, "Living specs not updated") {
		t.Errorf("unexpected nudge:\n%s", frame)
	}
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if wf.forTaskCalls != before {
		t.Errorf("ForTask called %d time(s) while opening the finish dialog", wf.forTaskCalls-before)
	}
}
