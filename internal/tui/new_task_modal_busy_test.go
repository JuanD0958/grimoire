package tui_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

// modalMarker is text only the new-task modal shows ("New manual task" is
// also a row in the Tickets list).
const modalMarker = "no tracker"

// newTaskBusy opens the new-task modal on a model with a short busy delay and
// tick, with the fake's Tasks gated by startHold when hold is true.
func newTaskBusy(t *testing.T, fs *fakeSessions, hold bool) *teatest.TestModel {
	t.Helper()
	if hold {
		fs.startHold = make(chan struct{})
	}
	wf := newTaskFake()
	m := tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: fs, Tasks: fakeTasks{fs},
		Tickets: newFakeTickets(), Integrations: &fakeIntegrations{}, Workflows: wf, Creator: &fakeCreator{tasks: fakeTasks{fs}},
		SkillPreview: func(workflow.Effective, workflow.Stage) string { return "" },
		Cwd:          "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥",
		BusyDelay: 20 * time.Millisecond, BusyTick: 10 * time.Millisecond})
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(120, 40))
	waitAll(t, tm, "ESM-123")
	tm.Type("3") // make sure the workflow list is loaded
	waitAll(t, tm, "software-development")
	tm.Type("1")
	waitAll(t, tm, "ESM-123")
	tm.Type("n")
	waitAll(t, tm, "New manual task", modalMarker)
	return tm
}

// fillNewTask types a title and description and picks the non-default workflow.
func fillNewTask(tm *teatest.TestModel) {
	tm.Type("Try things")
	press(tm, tea.KeyTab)
	tm.Type("some detail")
	press(tm, tea.KeyTab)
	press(tm, tea.KeyLeft)
}

func setCreateErr(fs *fakeSessions, err error) {
	fs.mu.Lock()
	fs.createErr = err
	fs.mu.Unlock()
}

func listsCount(fs *fakeSessions) int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return fs.lists
}

func startsCount(fs *fakeSessions) int {
	fs.mu.Lock()
	defer fs.mu.Unlock()
	return len(fs.starts)
}

// R1.S1, R1.S2: the modal stays open with the busy line, and a second Enter
// does not create twice.
func TestNewTaskStaysOpenWhileCreating(t *testing.T) {
	fs := newFakeSessions()
	tm := newTaskBusy(t, fs, true)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "Creating task…")
	press(tm, tea.KeyEnter) // ignored while the action runs
	close(fs.startHold)
	waitFor(t, tm, "TERM")
	if n := startsCount(fs); n != 1 {
		t.Errorf("CreateManual ran %d times, want 1", n)
	}
	_ = finalFrame(t, tm)
}

// R1.S1: while the call runs the form is still on screen with what was typed.
func TestNewTaskKeepsFieldsWhileCreating(t *testing.T) {
	fs := newFakeSessions()
	tm := newTaskBusy(t, fs, true)
	defer close(fs.startHold)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "Creating task…")
	frame := finalFrame(t, tm)
	for _, want := range []string{modalMarker, "Try things", "some detail", "Creating task…"} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame lacks %q:\n%s", want, frame)
		}
	}
}

// R1.S3: Esc does not cancel the creation and the modal stays open with its
// fields and the refusal in its busy line.
func TestNewTaskEscRefusedWhileCreating(t *testing.T) {
	fs := newFakeSessions()
	tm := newTaskBusy(t, fs, true)
	defer close(fs.startHold)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "Creating task…")
	press(tm, tea.KeyEscape)
	waitFor(t, tm, "can't be cancelled safely")
	frame := finalFrame(t, tm)
	for _, want := range []string{modalMarker, "Try things", "can't be cancelled safely"} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame lacks %q:\n%s", want, frame)
		}
	}
}

// R1.S4: ctrl+c opens the quit confirm over the form; declining returns to it.
func TestNewTaskQuitConfirmWhileCreating(t *testing.T) {
	fs := newFakeSessions()
	tm := newTaskBusy(t, fs, true)
	defer close(fs.startHold)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "Creating task…")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("n")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, modalMarker) || !strings.Contains(frame, "Try things") || strings.Contains(frame, "Quit Grimoire?") {
		t.Errorf("declining the quit did not return to the form:\n%s", frame)
	}
}

// R2.S1, R5.S1: a failed create keeps the modal, the fields and the workflow
// choice, and shows the error inside the modal.
func TestNewTaskCreateFailsKeepsModal(t *testing.T) {
	fs := newFakeSessions()
	setCreateErr(fs, errors.New("boom"))
	tm := newTaskBusy(t, fs, false)
	fillNewTask(tm)
	lists := listsCount(fs)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "boom")
	deadline := time.Now().Add(3 * time.Second)
	for listsCount(fs) <= lists && time.Now().Before(deadline) { // the list reloads: a failed create may leave a task behind
		time.Sleep(10 * time.Millisecond)
	}
	if listsCount(fs) <= lists {
		t.Error("task list was not reloaded after the failed create")
	}
	frame := finalFrame(t, tm)
	for _, want := range []string{modalMarker, "Try things", "some detail", "Bug fix", "boom"} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame lacks %q:\n%s", want, frame)
		}
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.views) != 0 {
		t.Errorf("session started: %v", fs.views)
	}
	if hasTask(fs, "LOCAL-9") {
		t.Errorf("task created: %v", fs.tasks)
	}
}

// R2.S2: Enter after a failure retries with the current fields and clears the error.
func TestNewTaskRetryAfterFailure(t *testing.T) {
	fs := newFakeSessions()
	setCreateErr(fs, errors.New("boom"))
	tm := newTaskBusy(t, fs, false)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "boom")
	setCreateErr(fs, nil)
	press(tm, tea.KeyEnter)
	waitFor(t, tm, "TERM")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "boom") || strings.Contains(frame, modalMarker) {
		t.Errorf("modal or error still shown after a successful retry:\n%s", frame)
	}
	if n := startsCount(fs); n != 1 {
		t.Errorf("task created %d times, want 1", n)
	}
}

// R2.S3, R2.S4: Esc closes the modal after a failure; reopening starts clean.
func TestNewTaskCloseAfterFailureThenReopen(t *testing.T) {
	fs := newFakeSessions()
	setCreateErr(fs, errors.New("boom"))
	tm := newTaskBusy(t, fs, false)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "boom")
	press(tm, tea.KeyEscape)
	tm.Type("n") // no wait: the reopened modal repaints the same cells
	frame := finalFrame(t, tm)
	for _, bad := range []string{"boom", "Try things", "some detail"} {
		if strings.Contains(frame, bad) {
			t.Errorf("reopened modal still shows %q:\n%s", bad, frame)
		}
	}
	if !strings.Contains(frame, modalMarker) {
		t.Errorf("modal not reopened:\n%s", frame)
	}
	if !strings.Contains(frame, "(default)") {
		t.Errorf("workflow did not reset to the default:\n%s", frame)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if hasTask(fs, "LOCAL-9") {
		t.Errorf("task created: %v", fs.tasks)
	}
}

// R2.S5: an empty title is caught before any call, even when creation would fail.
func TestNewTaskEmptyTitleMakesNoCall(t *testing.T) {
	fs := newFakeSessions()
	setCreateErr(fs, errors.New("boom"))
	tm := newTaskBusy(t, fs, false)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "A title is required")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "boom") {
		t.Errorf("CreateManual was called:\n%s", frame)
	}
}

// R3.S2: StartNew fails after the task exists: the modal closes and the
// notice names the task, so Enter cannot create a second one.
func TestNewTaskStartNewFailsClosesModal(t *testing.T) {
	fs := newFakeSessions()
	fs.mu.Lock()
	fs.startNewErr = errors.New("boom")
	fs.mu.Unlock()
	tm := newTaskBusy(t, fs, false)
	fillNewTask(tm)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "LOCAL-9 created, but starting its session failed: boom")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, modalMarker) {
		t.Errorf("modal still open:\n%s", frame)
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if !hasTask(fs, "LOCAL-9") {
		t.Errorf("task not kept: %v", fs.tasks)
	}
	if len(fs.views) != 0 {
		t.Errorf("session started: %v", fs.views)
	}
}

// Edge case: a long error wraps inside the modal and the frame keeps its size,
// also on a small terminal.
func TestNewTaskLongErrorFitsNarrow(t *testing.T) {
	fs := newFakeSessions()
	setCreateErr(fs, errors.New("creating the worktree failed: "+strings.Repeat("fatal: something went wrong with the repository; ", 4)))
	tm := newTaskBusy(t, fs, false)
	tm.Send(tea.WindowSizeMsg{Width: 60, Height: 20})
	tm.Type("Try things")
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "creating the worktree failed")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 60, 20)
	for _, want := range []string{modalMarker, "Try things", "creating the worktree failed", "esc cancel"} {
		if !strings.Contains(frame, want) {
			t.Errorf("frame lacks %q:\n%s", want, frame)
		}
	}
}

// A multi-line error (git stderr) shows its first line only, so it cannot
// overflow the modal height.
func TestNewTaskMultiLineErrorShowsFirstLine(t *testing.T) {
	fs := newFakeSessions()
	setCreateErr(fs, errors.New("git worktree add failed\nfatal: first detail\nhint: second detail\nhint: third detail"))
	tm := newTaskBusy(t, fs, false)
	tm.Send(tea.WindowSizeMsg{Width: 60, Height: 20})
	tm.Type("Try things")
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "git worktree add failed")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 60, 20)
	if strings.Contains(frame, "first detail") || strings.Contains(frame, "third detail") {
		t.Errorf("error lines after the first are shown:\n%s", frame)
	}
}
