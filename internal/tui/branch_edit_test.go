package tui_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

func newBranchModel(t *testing.T, fs *fakeSessions, wf *fakeWorkflows) *teatest.TestModel {
	t.Helper()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	return tm
}

// settle lets an instant fake Cmd (the branch check) land before the next key;
// keys sent while a check is pending are deliberately ignored.
func settle() { time.Sleep(200 * time.Millisecond) }

func waitStart(t *testing.T, fs *fakeSessions, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if starts(fs) == want {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("starts %q, want %q", starts(fs), want)
}

func starts(fs *fakeSessions) string {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return strings.Join(fs.starts, ",")
}

func TestPreflightBranchEditStartsWithBranch(t *testing.T) {
	fs := newFakeSessions()
	tm := newBranchModel(t, fs, newFakeWorkflows())
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start ESM-123", "b edit branch")
	tm.Type("b")
	waitAll(t, tm, "Branch › ", "feat/esm-123")
	// q, w, n must go to the field, not the dialog.
	for i := 0; i < 40; i++ {
		tm.Send(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	tm.Type("qwn-my-name")
	settle()
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	settle()
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitStart(t, fs, "ESM-123=qwn-my-name")
	_ = finalFrame(t, tm)
}

func TestPreflightBranchEscRevertsAndEnterKeepsDefault(t *testing.T) {
	fs := newFakeSessions()
	tm := newBranchModel(t, fs, newFakeWorkflows())
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start ESM-123")
	tm.Type("b")
	waitAll(t, tm, "Branch › ")
	tm.Type("zzz")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape}) // revert, stay in the dialog
	settle()
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitStart(t, fs, "ESM-123=feat/esm-123-add-retry-policy")
	_ = finalFrame(t, tm)
}

func TestPreflightBranchInvalidBlocksStart(t *testing.T) {
	fs := newFakeSessions()
	tm := newBranchModel(t, fs, newFakeWorkflows())
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start ESM-123")
	tm.Type("b")
	waitAll(t, tm, "Branch › ")
	tm.Type("-bad")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	settle()
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // disabled: !OK
	settle()
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "invalid branch name") || !strings.Contains(frame, "Fix the problems above") {
		t.Errorf("no inline error:\n%s", frame)
	}
	if got := starts(fs); got != "" {
		t.Errorf("started with %q", got)
	}
}

func TestPreflightBranchEnterIgnoredWhilePending(t *testing.T) {
	fs := newFakeSessions()
	fs.gate = make(chan struct{})
	tm := newBranchModel(t, fs, newFakeWorkflows())
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start ESM-123")
	tm.Type("b")
	waitAll(t, tm, "Branch › ")
	tm.Type("x")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // confirms the edit; check is held by the gate
	waitAll(t, tm, "Checking the branch name")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // ignored while pending
	tm.Type("n")                                 // ignored too
	close(fs.gate)
	settle()
	if got := starts(fs); got != "" {
		t.Fatalf("started while the check was pending: %q", got)
	}
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitStart(t, fs, "ESM-123=feat/esm-123-add-retry-policyx")
	_ = finalFrame(t, tm)
}

func TestPreflightBranchNoopForExistingTask(t *testing.T) {
	fs := newFakeSessions() // LOCAL-1 exists
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, newFakeWorkflows()), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("j") // ESM-130
	tm.Type("j") // LOCAL-1 (rows: 2 tickets, local tasks, "+ New manual task")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start LOCAL-1")
	tm.Type("b")
	tm.Type("zz")
	settle()
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitStart(t, fs, "LOCAL-1=")
	_ = finalFrame(t, tm)
}

func TestPreflightWorkflowAndBranchBothReachStart(t *testing.T) {
	fs := newFakeSessions()
	wf := newFakeWorkflows()
	tm := newBranchModel(t, fs, wf)
	tm.Type("j") // ESM-130, a Bug
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start ESM-130", "bug-fix", "w change")
	tm.Type("w")
	waitAll(t, tm, "software-development")
	tm.Type("b")
	waitAll(t, tm, "Branch › ")
	tm.Type("-x")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	settle()
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitStart(t, fs, "ESM-130=feat/esm-130-fix-pagination-bug-x")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if strings.Join(wf.selected, ",") != "ESM-130=software-development" {
		t.Errorf("selected %v", wf.selected)
	}
}
