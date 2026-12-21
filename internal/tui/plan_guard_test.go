package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// guardPlan opens ESM-123's Plan tab with research done and planning awaiting
// approval (planning is selected). setup may adjust the fake first.
func guardPlan(t *testing.T, setup func(*fakeWorkflows)) (*teatest.TestModel, *fakeWorkflows) {
	t.Helper()
	return guardPlanWith(t, setup, nil, "awaiting approval", "a approve")
}

// guardPlanWith is guardPlan with a hook that edits the task state before the
// Plan tab first loads, and the texts to wait for.
func guardPlanWith(t *testing.T, setup func(*fakeWorkflows), prep func(*workflow.TaskState), waits ...string) (*teatest.TestModel, *fakeWorkflows) {
	t.Helper()
	wf := newFakeWorkflows()
	if setup != nil {
		setup(wf)
	}
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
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
	if prep != nil {
		prep(st)
	}
	wf.mu.Unlock()
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Type("P")
	waitAll(t, tm, waits...)
	return tm, wf
}

func openEvidence(wf *fakeWorkflows, n int) {
	var reqs []workflow.EvidenceRequest
	for i := 0; i < n; i++ {
		reqs = append(reqs, workflow.EvidenceRequest{ID: "E" + string(rune('1'+i)), Status: "open", Title: "q"})
	}
	wf.evidence = map[string][]workflow.EvidenceRequest{"ESM-123": reqs}
}

func locked[T any](wf *fakeWorkflows, get func() T) T {
	wf.mu.Lock()
	defer wf.mu.Unlock()
	return get()
}

func skippedCount(wf *fakeWorkflows) int { return locked(wf, func() int { return len(wf.skipped) }) }
func adoptedCount(wf *fakeWorkflows) int { return locked(wf, func() int { return wf.adopted }) }

func approvedCount(wf *fakeWorkflows) int { return locked(wf, func() int { return len(wf.approved) }) }

// R1.S1
func TestPlanApproveWithoutEvidenceIsImmediate(t *testing.T) {
	tm, wf := guardPlan(t, nil)
	tm.Type("a")
	waitFor(t, tm, "Planning approved")
	if n := approvedCount(wf); n != 1 {
		t.Errorf("approved %d", n)
	}
	_ = finalFrame(t, tm)
}

// R1.S3: research is done, not awaiting approval.
func TestPlanApproveWrongState(t *testing.T) {
	tm, wf := guardPlan(t, nil)
	tm.Type("k") // Research
	tm.Type("a")
	waitFor(t, tm, "Research isn't awaiting approval")
	if n := approvedCount(wf); n != 0 {
		t.Errorf("approved %d", n)
	}
	_ = finalFrame(t, tm)
}

// R1.S2: a stale approval can be approved again.
func TestPlanApproveStaleReapproves(t *testing.T) {
	tm, wf := guardPlanWith(t, nil, func(st *workflow.TaskState) {
		st.Stages["planning"] = &workflow.StageStatus{State: workflow.Approved, Stale: true}
	}, "approved · stale")
	tm.Type("j") // Planning is not selected by default: it isn't awaiting
	tm.Type("a")
	waitFor(t, tm, "Planning approved")
	if n := approvedCount(wf); n != 1 {
		t.Errorf("approved %d, want 1", n)
	}
	_ = finalFrame(t, tm)
}

// R2.S1, R5.S1
func TestPlanApproveWithOpenEvidenceConfirms(t *testing.T) {
	tm, wf := guardPlan(t, func(wf *fakeWorkflows) { openEvidence(wf, 2) })
	tm.Type("a")
	waitAll(t, tm, "Approve Planning with 2 evidence request(s) still open", "y confirm · any other key cancels")
	if n := approvedCount(wf); n != 0 {
		t.Fatalf("approved before confirming: %d", n)
	}
	tm.Type("y")
	waitFor(t, tm, "Planning approved")
	if n := approvedCount(wf); n != 1 {
		t.Errorf("approved %d", n)
	}
	_ = finalFrame(t, tm)
}

// R2.S2: any other key cancels and does nothing else (j doesn't move).
func TestPlanApproveConfirmCancel(t *testing.T) {
	for _, k := range []string{"n", "j", "esc"} {
		t.Run(k, func(t *testing.T) {
			tm, wf := guardPlan(t, func(wf *fakeWorkflows) { openEvidence(wf, 1) })
			tm.Type("a")
			waitFor(t, tm, "y confirm")
			if k == "esc" {
				tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
			} else {
				tm.Type(k)
			}
			waitFor(t, tm, "a approve") // the hint is back, planning still selected
			if n := approvedCount(wf); n != 0 {
				t.Errorf("approved %d", n)
			}
			_ = finalFrame(t, tm)
		})
	}
}

// R2.S3: no reviewed draft means the existing notice, never a confirm.
func TestPlanCreatorInstallUnreviewedDraftNoConfirm(t *testing.T) {
	wf := creatorPlanFake()
	openEvidence(wf, 1)
	wf.review = workflows.DraftReview{Mode: workflow.CreatorCreate, ID: "taken", Problems: []string{"already installed"}}
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "awaiting approval", "Draft review")
	tm.Type("a")
	waitFor(t, tm, "The draft can't be installed yet")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "y confirm") {
		t.Error("asked to confirm an uninstallable draft")
	}
	if n := approvedCount(wf); n != 0 {
		t.Errorf("approved %d", n)
	}
}

// R2.S4: with open evidence the install is confirmed, then quotes the reviewed hash.
func TestPlanCreatorInstallWithEvidenceConfirmsWithHash(t *testing.T) {
	wf := creatorPlanFake()
	openEvidence(wf, 1)
	wf.review = workflows.DraftReview{Mode: workflow.CreatorCreate, ID: "rev-flow", Hash: "0123456789abcdef"}
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "awaiting approval", "0123456789ab")
	tm.Type("a")
	waitFor(t, tm, "Approve Install with 1 evidence request(s) still open")
	if n := approvedCount(wf); n != 0 {
		t.Fatalf("approved before confirming: %d", n)
	}
	tm.Type("y")
	waitFor(t, tm, "Install approved")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approveOpts) != 1 || wf.approveOpts[0].DraftHash != "0123456789abcdef" {
		t.Errorf("approve options %+v", wf.approveOpts)
	}
}

// R3.S1, R3.S2: keys are handled in order, so cancel then ask again then y
// skips exactly once.
func TestPlanSkipConfirm(t *testing.T) {
	tm, wf := guardPlan(t, func(wf *fakeWorkflows) { wf.eff.Stages[2].Optional = true })
	tm.Type("j") // Implementation (optional)
	tm.Type("s")
	waitFor(t, tm, "Skip Implementation? It can't be undone")
	tm.Type("n") // cancels
	tm.Type("s")
	tm.Type("y")
	waitFor(t, tm, "Implementation skipped")
	_ = finalFrame(t, tm)
	if got := skippedCount(wf); got != 1 {
		t.Errorf("skipped %d, want 1", got)
	}
}

// R3.S3, R6.S2
func TestPlanSkipNonOptional(t *testing.T) {
	tm, wf := guardPlan(t, nil)
	tm.Type("s")
	waitFor(t, tm, "Planning can't be skipped")
	if got := skippedCount(wf); got != 0 {
		t.Errorf("skipped %d", got)
	}
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "s skip") {
		t.Error("hint offers s skip on a non-optional stage")
	}
}

// R4.S1, R4.S2: cancel adopts nothing; asking again and y adopts once.
func TestPlanAdoptConfirm(t *testing.T) {
	tm, wf := guardPlan(t, func(wf *fakeWorkflows) { wf.changed = true })
	tm.Type("A")
	waitFor(t, tm, "Adopt the updated workflow? It regenerates the skills and can't be undone")
	tm.Type("n")
	tm.Type("A")
	tm.Type("y")
	waitFor(t, tm, "Adopted the updated workflow")
	_ = finalFrame(t, tm)
	if got := adoptedCount(wf); got != 1 {
		t.Errorf("adopted %d, want 1", got)
	}
}

// R4.S3: with nothing changed A is not a Plan-tab action: it opens the
// Activity tab as everywhere else and adopts nothing.
func TestPlanAdoptNothingToAdopt(t *testing.T) {
	tm, wf := guardPlan(t, nil)
	tm.Type("A")
	waitFor(t, tm, "older/newer") // the Activity tab
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Adopt the updated workflow?") {
		t.Error("asked to adopt with no change")
	}
	if adoptedCount(wf) != 0 {
		t.Error("adopted")
	}
}

// R5.S2: the stage stopped awaiting approval while the confirm was pending.
func TestPlanConfirmRechecksState(t *testing.T) {
	tm, wf := guardPlan(t, func(wf *fakeWorkflows) { openEvidence(wf, 1) })
	tm.Type("a")
	waitFor(t, tm, "y confirm")
	wf.mu.Lock()
	wf.st("ESM-123").Stages["planning"].State = workflow.Approved
	wf.evidence = nil // the change in open requests makes the tab reload
	wf.mu.Unlock()
	waitFor(t, tm, "approved")
	tm.Type("y")
	waitFor(t, tm, "Planning isn't awaiting approval any more")
	if n := approvedCount(wf); n != 0 {
		t.Errorf("approved %d, want 0", n)
	}
	_ = finalFrame(t, tm)
}

// R7.S1: the approved row shows when it was approved (local time).
func TestPlanRowShowsApprovalTime(t *testing.T) {
	tm, wf := guardPlan(t, nil)
	tm.Type("a")
	waitFor(t, tm, "Planning approved")
	wf.mu.Lock()
	at := wf.st("ESM-123").Stages["planning"].Approval.At.Local().Format("15:04")
	wf.mu.Unlock()
	if frame := finalFrame(t, tm); !strings.Contains(frame, "approved · "+at) {
		t.Errorf("row doesn't show approved · %s:\n%s", at, frame)
	}
}

// R5.S4: a second y after confirming doesn't approve or ask again.
func TestPlanConfirmAnswersOnce(t *testing.T) {
	tm, wf := guardPlan(t, func(wf *fakeWorkflows) { openEvidence(wf, 1) })
	tm.Type("a")
	waitFor(t, tm, "y confirm")
	tm.Type("y")
	tm.Type("y")
	waitFor(t, tm, "Planning approved")
	_ = finalFrame(t, tm)
	if n := approvedCount(wf); n != 1 {
		t.Errorf("approved %d, want 1", n)
	}
}

// R1.S3 (in progress): a stage that is still being worked on isn't approvable.
func TestPlanApproveInProgressStage(t *testing.T) {
	tm, wf := guardPlanWith(t, nil, func(st *workflow.TaskState) {
		st.Stages["planning"] = &workflow.StageStatus{State: workflow.InProgress}
	}, "Planning")
	tm.Type("j") // Research is selected by default; move to Planning
	tm.Type("a")
	waitFor(t, tm, "Planning isn't awaiting approval · in-progress")
	if n := approvedCount(wf); n != 0 {
		t.Errorf("approved %d", n)
	}
	_ = finalFrame(t, tm)
}

// Review M2: the install approval quotes the hash of the draft the user was
// asked about, even if the review refreshes before they press y.
func TestPlanCreatorInstallConfirmKeepsAskedHash(t *testing.T) {
	wf := creatorPlanFake()
	openEvidence(wf, 1)
	wf.review = workflows.DraftReview{Mode: workflow.CreatorCreate, ID: "rev-flow", Hash: "aaaaaaaaaaaa1111"}
	tm := openPlanTab(t, wf)
	waitAll(t, tm, "awaiting approval", "aaaaaaaaaaaa")
	tm.Type("a")
	waitFor(t, tm, "y confirm")
	wf.mu.Lock()
	wf.review.Hash = "bbbbbbbbbbbb2222" // the draft changed
	openEvidence(wf, 2)                 // a change in open requests reloads the tab and its review
	wf.mu.Unlock()
	waitFor(t, tm, "bbbbbbbbbbbb")
	tm.Type("y")
	waitFor(t, tm, "Install approved")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.approveOpts) != 1 || wf.approveOpts[0].DraftHash != "aaaaaaaaaaaa1111" {
		t.Errorf("approve options %+v, want the hash asked about", wf.approveOpts)
	}
}
