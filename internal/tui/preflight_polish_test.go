package tui_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
)

func enter() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyEnter} }

// openStart presses Enter on ESM-123 (a Task, not a Bug) to open its Start dialog.
func openStart(t *testing.T, fs *fakeSessions, wf *fakeWorkflows) *teatest.TestModel {
	t.Helper()
	tm := newBranchModel(t, fs, wf)
	tm.Send(enter()) // callers wait for what they need: the frame streams only changed cells
	return tm
}

func calls(fs *fakeSessions) int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.preflightCalls
}

// waitCalls waits until Preflight ran n times and the result had time to land.
// Identical frames stream no output, so a reopened modal can't be waited on.
func waitCalls(t *testing.T, fs *fakeSessions, n int) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for calls(fs) < n && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if got := calls(fs); got != n {
		t.Fatalf("Preflight calls = %d, want %d", got, n)
	}
	settle()
}

func TestPreflightWorkflowOptionsInline(t *testing.T) {
	tm := openStart(t, newFakeSessions(), newFakeWorkflows())
	waitAll(t, tm, "software-development › 2/3", "w change") // R1.S1
	tm.Type("w")
	waitAll(t, tm, "technical-investigation › 3/3") // R1.S2
	tm.Type("w")
	waitAll(t, tm, "bug-fix › 1/3") // wraps
	if frame := finalFrame(t, tm); !strings.Contains(frame, "‹ bug-fix › 1/3") {
		t.Errorf("no ‹ › notation:\n%s", frame)
	}
}

func TestPreflightSingleWorkflowNoNotation(t *testing.T) {
	wf := newFakeWorkflows()
	wf.choice = &workflows.Choice{Suggested: "software-development", Options: []string{"software-development"}}
	tm := openStart(t, newFakeSessions(), wf)
	waitAll(t, tm, "software-development")
	tm.Type("w")
	waitAll(t, tm, "Only one workflow is available") // R2.S3
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "‹") || strings.Contains(frame, "w change") {
		t.Errorf("single option shows the picker:\n%s", frame) // R1.S3
	}
}

func TestPreflightLockedWorkflow(t *testing.T) {
	wf := newFakeWorkflows()
	wf.choice = &workflows.Choice{Suggested: "bug-fix", Options: []string{"bug-fix", "software-development"}, Locked: true}
	tm := openStart(t, newFakeSessions(), wf)
	waitAll(t, tm, "bug-fix", "locked: a stage already started") // R2.S1
	tm.Type("w")
	waitAll(t, tm, "Workflow is locked: a stage already started") // R2.S2
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "‹") {
		t.Errorf("locked workflow shows the picker:\n%s", frame)
	}
}

func TestPreflightRerun(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightFails = 2
	tm := openStart(t, fs, newFakeWorkflows())
	waitAll(t, tm, "The repository is missing", "r re-run checks") // R3.S1
	tm.Type("r")
	waitCalls(t, fs, 2) // R3.S3: still failing, reopened with the hint
	tm.Type("r")
	waitCalls(t, fs, 3)
	waitAll(t, tm, "create worktree + start session") // R3.S2
	tm.Type("r")                                      // R3.S7
	waitAll(t, tm, "All checks passed")
	if got := calls(fs); got != 3 {
		t.Errorf("r re-ran passing checks: %d calls", got)
	}
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "re-run checks") {
		t.Errorf("r hint shown with all checks passing:\n%s", frame)
	}
}

func TestPreflightRerunKeepsPick(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightFails = 1
	tm := openStart(t, fs, newFakeWorkflows())
	waitAll(t, tm, "r re-run checks")
	tm.Type("w") // software-development → technical-investigation
	waitAll(t, tm, "technical-investigation")
	tm.Type("r")
	waitCalls(t, fs, 2)
	frame := finalFrame(t, tm) // R3.S4
	if !strings.Contains(frame, "‹ technical-investigation › 3/3") || !strings.Contains(frame, "create worktree") {
		t.Errorf("pick lost after re-run:\n%s", frame)
	}
}

func TestPreflightRerunDropsInvalidPick(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightFails = 1
	wf := newFakeWorkflows()
	tm := openStart(t, fs, wf)
	waitAll(t, tm, "r re-run checks")
	tm.Type("w")
	waitAll(t, tm, "technical-investigation")
	// The workflow disappears before the re-run.
	wf.mu.Lock()
	wf.choice = &workflows.Choice{Suggested: "software-development", Options: []string{"software-development", "bug-fix"}}
	wf.mu.Unlock()
	tm.Type("r")
	waitCalls(t, fs, 2)
	frame := finalFrame(t, tm) // R3.S5
	if !strings.Contains(frame, "‹ software-development › 1/2") || strings.Contains(frame, "technical-investigation") {
		t.Errorf("invalid pick kept after re-run:\n%s", frame)
	}
}

func TestPreflightRerunCancel(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightFails = 1
	tm := openStart(t, fs, newFakeWorkflows())
	waitAll(t, tm, "r re-run checks")
	fs.mu.Lock()
	fs.preflightHold = make(chan struct{})
	fs.mu.Unlock()
	tm.Type("r")
	waitAll(t, tm, "Checking ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape}) // R3.S6
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Start ESM-123") {
		t.Errorf("modal reopened after cancel:\n%s", frame)
	}
}

func TestPreflightNewSessionNotices(t *testing.T) {
	fs := newFakeSessions()
	tm := openStart(t, fs, newFakeWorkflows())
	waitAll(t, tm, "create worktree + start session")
	tm.Type("n")
	waitAll(t, tm, "No earlier session: Enter starts the first one") // R4.S1
	if got := starts(fs); got != "" {
		t.Errorf("n started %q", got)
	}
	_ = finalFrame(t, tm)
}

func TestPreflightNewSessionNoticeWhenChecksFail(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightFails = 1
	tm := openStart(t, fs, newFakeWorkflows())
	waitAll(t, tm, "r re-run checks")
	tm.Type("n")
	waitAll(t, tm, "Fix the problems above first") // R4.S2
	tm.Type("z")
	tm.Send(enter()) // R5.S1
	if got := starts(fs); got != "" {
		t.Errorf("started %q", got)
	}
	if frame := finalFrame(t, tm); !strings.Contains(frame, "Fix the problems above first") {
		t.Errorf("no notice after enter:\n%s", frame)
	}
}

func TestPreflightPendingBranchCheckNotices(t *testing.T) {
	for _, k := range []string{"n", "r", "b", "enter"} { // R4.S3, R5.S2
		t.Run(k, func(t *testing.T) {
			fs := newFakeSessions()
			fs.gate = make(chan struct{})
			tm := openStart(t, fs, newFakeWorkflows())
			waitAll(t, tm, "create worktree + start session")
			tm.Type("b")
			waitAll(t, tm, "Branch › ")
			tm.Type("x")
			tm.Send(enter())
			waitAll(t, tm, "Checking the branch name")
			if k == "enter" {
				tm.Send(enter())
			} else {
				tm.Type(k)
			}
			waitAll(t, tm, "Wait for the branch check")
			close(fs.gate)
			settle()
			if frame := finalFrame(t, tm); strings.Contains(frame, "Wait for the branch check") {
				t.Errorf("stale notice after the check finished:\n%s", frame)
			}
			if got := starts(fs); got != "" {
				t.Errorf("started %q", got)
			}
			if got := calls(fs); got != 1 {
				t.Errorf("Preflight calls = %d, want 1", got)
			}
		})
	}
}

func TestPreflightNewSessionStartsWithEarlierSessions(t *testing.T) {
	fs := newFakeSessions() // LOCAL-1 exists
	fs.hasSessions = true
	tm := newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, newFakeWorkflows())
	m := teatest.NewTestModel(t, tm, teatest.WithInitialTermSize(140, 44))
	waitFor(t, m, "LOCAL-1")
	m.Type("j")
	m.Type("j")
	m.Send(enter())
	waitAll(t, m, "Start LOCAL-1", "new session") // R4.S4
	m.Type("n")
	waitStart(t, fs, "LOCAL-1=")
	_ = finalFrame(t, m)
}

func TestPreflightBranchNoticeForExistingTask(t *testing.T) {
	fs := newFakeSessions() // LOCAL-1 exists
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, newFakeWorkflows()), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("j")
	tm.Type("j")
	tm.Send(enter())
	waitAll(t, tm, "Start LOCAL-1")
	tm.Type("b")
	waitAll(t, tm, "The branch of an existing task can't be changed") // R5.S3
	_ = finalFrame(t, tm)
}

func TestPreflightNoticeClearsAndStaysInModal(t *testing.T) {
	tm := openStart(t, newFakeSessions(), newFakeWorkflows())
	waitAll(t, tm, "create worktree + start session")
	tm.Type("n")
	waitAll(t, tm, "No earlier session")
	tm.Type("z") // R5.S5: any other key clears it
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "No earlier session") {
		t.Errorf("notice not cleared:\n%s", frame)
	}
}

func TestPreflightNoticeNotKeptOnReopen(t *testing.T) {
	tm := openStart(t, newFakeSessions(), newFakeWorkflows())
	waitAll(t, tm, "create worktree + start session")
	tm.Type("n")
	waitAll(t, tm, "No earlier session")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Send(enter())
	settle()
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "No earlier session") {
		t.Errorf("stale notice after reopening:\n%s", frame)
	}
}

func TestPreflightBranchNoticeWithoutValidProject(t *testing.T) {
	fs := newFakeSessions()
	fs.badProject = true
	tm := openStart(t, fs, newFakeWorkflows())
	waitAll(t, tm, "project.yaml", "r re-run checks")
	tm.Type("b")
	waitAll(t, tm, "No branch to edit until project.yaml is valid") // R5.S4
	_ = finalFrame(t, tm)
}

func TestPreflightLongWorkflowIDKeepsHintsTogether(t *testing.T) {
	wf := newFakeWorkflows()
	wf.choice = &workflows.Choice{Suggested: "technical-investigation", Options: []string{"bug-fix", "software-development", "technical-investigation"}}
	tm := openStart(t, newFakeSessions(), wf)
	waitAll(t, tm, "technical-investigation")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "from type Story · w change") {
		t.Errorf("hints split across lines:\n%s", frame)
	}
}
