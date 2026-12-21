package tui_test

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/task"
)

// startSession opens ESM-123 and returns in TERM mode.
func startSession(t *testing.T, tm *teatest.TestModel) {
	t.Helper()
	waitFor(t, tm, "ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Start ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
}

func TestContextChangesActivityTabs(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(140, 44))
	startSession(t, tm)

	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Type("C")
	waitAll(t, tm, "Launch command", "--session-id", "conventions.md")

	tm.Type("D") // NAV: D → Changes
	waitAll(t, tm, "2 files", "api/retry.go", "never pushed")

	tm.Type("A")
	waitAll(t, tm, "(by juan)", "/grimoire:plan for ESM-123")

	tm.Type("[") // back to Changes
	waitFor(t, tm, "tab back")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 140, 44)
}

func TestFinishTaskRemovesWorktreeAndBranch(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(140, 44))
	startSession(t, tm)
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Type("d")
	waitAll(t, tm, "Finish ESM-123", "it will be stopped first")
	tm.Type("w")
	waitFor(t, tm, "Remove the worktree")
	tm.Type("y")
	waitFor(t, tm, "they will be lost")
	tm.Type("y")
	waitFor(t, tm, "branch deleted")
	_ = finalFrame(t, tm)

	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.finished) != 1 {
		t.Fatalf("finished %v", fs.finished)
	}
	if o := fs.finished[0]; !o.RemoveWorktree || !o.DeleteBranch || !o.Force {
		t.Errorf("options %+v", o)
	}
	for _, v := range fs.views {
		if v.TaskKey == "ESM-123" && v.State.Live() {
			t.Error("session not stopped before finishing")
		}
	}
	for _, tk := range fs.tasks {
		if tk.Key == "ESM-123" && tk.Status != task.Done {
			t.Errorf("status %s", tk.Status)
		}
	}
}

func TestFinishKeepWorktree(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(100, 30))
	waitFor(t, tm, "LOCAL-1")
	// Select the LOCAL-1 task row (after the two tickets).
	tm.Type("j")
	tm.Type("j")
	tm.Type("d")
	waitFor(t, tm, "Finish LOCAL-1")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "LOCAL-1: marked done")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 100, 30)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.finished) != 1 || fs.finished[0].RemoveWorktree || fs.finished[0].DeleteBranch {
		t.Errorf("finished %+v", fs.finished)
	}
}

// waitAll waits until every string has appeared in the output stream (the
// renderer emits only changed cells, so they may arrive in one frame).
func waitAll(t *testing.T, tm *teatest.TestModel, want ...string) {
	t.Helper()
	var seen strings.Builder
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		seen.WriteString(ansi.Strip(string(b)))
		for _, w := range want {
			if !strings.Contains(seen.String(), w) {
				return false
			}
		}
		return true
	}, teatest.WithDuration(3*time.Second))
}

// At the minimum size every new surface must fit the frame exactly.
func TestNarrowTabsHelpFinish(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(60, 20))
	waitFor(t, tm, "ESM-123")
	tm.Type("j")
	tm.Type("j") // LOCAL-1 (has a task)
	tm.Type("D")
	waitAll(t, tm, "files")
	tm.Type("?")
	waitAll(t, tm, "j/k scroll")
	tm.Type("j")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Type("d")
	waitAll(t, tm, "Finish LOCAL-1")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 60, 20)
}

// LOCAL-12 R2.S2, R3.S1, R9.S5: the Changes tab opens on the explorer, shows the
// selected file, and `d` still opens the finish modal.
func TestChangesExplorerEndToEnd(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj") // LOCAL-1 task row
	tm.Type("D")
	waitAll(t, tm, "2 files", "▾ api/", "api/retry.go", "+ // Retry retries.", "change 1/1", "tab back")
	tm.Type("j") // notes.txt
	waitAll(t, tm, "notes.txt")
	tm.Type("d")
	waitAll(t, tm, "Finish LOCAL-1")
}

// LOCAL-12 goldens: the explorer over the file view, in a wide and a narrow terminal.
func TestChangesExplorerGolden(t *testing.T) {
	for _, size := range []struct {
		name string
		w, h int
	}{{"wide", 140, 44}, {"small", 80, 24}} {
		t.Run(size.name, func(t *testing.T) {
			tm := teatest.NewTestModel(t, newModelWith(registered(), newFakeSessions()), teatest.WithInitialTermSize(size.w, size.h))
			waitFor(t, tm, "ESM-123")
			tm.Type("j")
			tm.Type("j") // LOCAL-1 (has a task)
			tm.Type("D")
			waitAll(t, tm, "2 files", "Retry retries", "change 1/1")
			golden.RequireEqual(t, []byte(finalFrame(t, tm)))
		})
	}
}
