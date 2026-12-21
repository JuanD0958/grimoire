package tui_test

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

func newTaskFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global},
		{ID: "broken", Name: "Broken", Err: errors.New("bad yaml")},
		{ID: workflow.CreatorID, Name: "Workflow creator", Source: workflow.Protected},
		{ID: "software-development", Name: "Software Development", Source: workflow.Global, Default: true},
	}
	return wf
}

func openNewTaskModal(t *testing.T, wf *fakeWorkflows, fs *fakeSessions) *teatest.TestModel {
	t.Helper()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(120, 40))
	waitAll(t, tm, "ESM-123")
	tm.Type("3") // make sure the workflow list is loaded
	waitAll(t, tm, "software-development")
	tm.Type("1")
	waitAll(t, tm, "ESM-123")
	tm.Type("n")
	waitAll(t, tm, "New manual task")
	return tm
}

func press(tm *teatest.TestModel, code rune) { tm.Send(tea.KeyPressMsg{Code: code}) }

// R1.S1, R2.S2, R2.S3
func TestNewTaskModalShowsWorkflowField(t *testing.T) {
	tm := openNewTaskModal(t, newTaskFake(), newFakeSessions())
	frame := finalFrame(t, tm)
	for _, want := range []string{"Workflow    ›", "Software Development (default)"} {
		if !strings.Contains(frame, want) {
			t.Errorf("missing %q:\n%s", want, frame)
		}
	}
	if strings.Contains(frame, "Broken") || strings.Contains(frame, "Workflow creator") {
		t.Errorf("errored or protected workflow offered:\n%s", frame)
	}
	assertFrame(t, frame, 120, 40)
}

// R1.S1 golden of the modal with the field focused.
func TestNewTaskModalGolden(t *testing.T) {
	tm := openNewTaskModal(t, newTaskFake(), newFakeSessions())
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	waitAll(t, tm, "←→ workflow")
	golden.RequireEqual(t, []byte(finalFrame(t, tm)))
}

// R1.S2, R1.S3, R3.S1, R3.S5: tab to the field, cycle, create from it.
func TestNewTaskNonDefaultWorkflow(t *testing.T) {
	wf, fs := newTaskFake(), newFakeSessions()
	tm := openNewTaskModal(t, wf, fs)
	tm.Type("Try things")
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyLeft) // Software Development → Bug fix
	waitAll(t, tm, "Bug fix")
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "TERM")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.selected) != 1 || wf.selected[0] != "LOCAL-9=bug-fix" {
		t.Errorf("selected %v", wf.selected)
	}
}

// R1.S3 wrap, R1.S4 letters stay in text fields, R1.S2 cycle back to Title.
func TestNewTaskWorkflowKeys(t *testing.T) {
	wf, fs := newTaskFake(), newFakeSessions()
	tm := openNewTaskModal(t, wf, fs)
	tm.Type("hello") // h and l belong to the title
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	tm.Type("l") // wraps to Bug fix
	waitAll(t, tm, "Bug fix")
	tm.Type("h") // back to the default
	waitAll(t, tm, "Software Development (default)")
	press(tm, tea.KeyTab) // back to the title
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "TERM")
	_ = finalFrame(t, tm)
	fs.mu.Lock()
	created := hasTitle(fs, "LOCAL-9", "hello")
	fs.mu.Unlock()
	if !created {
		t.Errorf("task LOCAL-9 with title hello not created: %v", fs.tasks)
	}
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.selected) != 0 {
		t.Errorf("Select called for the default: %v", wf.selected)
	}
}

// R1.S6: reopening resets the selection and the focus.
func TestNewTaskWorkflowResetsOnReopen(t *testing.T) {
	wf, fs := newTaskFake(), newFakeSessions()
	tm := openNewTaskModal(t, wf, fs)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyRight)
	waitAll(t, tm, "Bug fix")
	press(tm, tea.KeyEscape)
	tm.Type("n")
	waitAll(t, tm, "Software Development (default)")
	tm.Type("Again")
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "TERM")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.selected) != 0 {
		t.Errorf("Select called for the default: %v", wf.selected)
	}
}

// R1.S5: a single option keeps the field and ignores the arrows.
func TestNewTaskSingleWorkflow(t *testing.T) {
	tm := openNewTaskModal(t, newFakeWorkflows(), newFakeSessions())
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyRight)
	if frame := finalFrame(t, tm); !strings.Contains(frame, "‹ Software Development (default) ›") {
		t.Errorf("selection changed or field hidden:\n%s", frame)
	}
}

// R3.S3: Select fails, so no session starts and the task is kept.
func TestNewTaskSelectFails(t *testing.T) {
	wf, fs := newTaskFake(), newFakeSessions()
	tm := openNewTaskModal(t, wf, fs)
	wf.mu.Lock()
	wf.selectErr = errors.New("boom")
	wf.mu.Unlock()
	tm.Type("Try things")
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyLeft) // a non-default workflow, so Select is called
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "LOCAL-9 created, but selecting workflow bug-fix failed: boom")
	if frame := finalFrame(t, tm); strings.Contains(frame, modalMarker) {
		t.Errorf("modal still open after the task was created:\n%s", frame) // R3.S1
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if len(fs.views) != 0 {
		t.Errorf("session started: %v", fs.views)
	}
	if !hasTask(fs, "LOCAL-9") {
		t.Errorf("task not kept: %v", fs.tasks)
	}
}

// R3.S4: no title, nothing is created, whichever field is focused.
func TestNewTaskTitleRequiredFromWorkflowField(t *testing.T) {
	wf, fs := newTaskFake(), newFakeSessions()
	tm := openNewTaskModal(t, wf, fs)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab)
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "A title is required")
	_ = finalFrame(t, tm)
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if hasTask(fs, "LOCAL-9") {
		t.Errorf("created %v", fs.tasks)
	}
}

// R4.S2: nothing selectable hides the field and skips Select.
func TestNewTaskNothingSelectable(t *testing.T) {
	wf, fs := newFakeWorkflows(), newFakeSessions()
	wf.list = []workflows.Summary{{ID: "broken", Err: errors.New("bad")}, {ID: workflow.CreatorID, Source: workflow.Protected}}
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(120, 40))
	waitAll(t, tm, "ESM-123")
	tm.Type("n")
	waitAll(t, tm, "New manual task")
	press(tm, tea.KeyTab)
	press(tm, tea.KeyTab) // two stops: back on the title
	tm.Type("Plain")
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "TERM")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Workflow    ›") {
		t.Errorf("field shown:\n%s", frame)
	}
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.selected) != 0 {
		t.Errorf("selected %v", wf.selected)
	}
}

func hasTask(fs *fakeSessions, key string) bool {
	for _, tk := range fs.tasks {
		if tk.Key == key {
			return true
		}
	}
	return false
}

func hasTitle(fs *fakeSessions, key, title string) bool {
	for _, tk := range fs.tasks {
		if tk.Key == key && tk.Title == title {
			return true
		}
	}
	return false
}

// R1.S2 backwards: shift+tab and up go back through the stops.
func TestNewTaskBackwardsFocus(t *testing.T) {
	wf, fs := newTaskFake(), newFakeSessions()
	tm := openNewTaskModal(t, wf, fs)
	tm.Type("Back")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}) // Title → Workflow
	press(tm, tea.KeyLeft)                                        // Software Development → Bug fix
	waitAll(t, tm, "Bug fix")
	press(tm, tea.KeyUp) // Workflow → Description
	tm.Type("l")         // typed into the description, selection unchanged
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "TERM")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.selected) != 1 || wf.selected[0] != "LOCAL-9=bug-fix" {
		t.Errorf("selected %v", wf.selected)
	}
}

// R4.S3: no workflows service, the field is hidden and creation works.
func TestNewTaskWithoutWorkflowsService(t *testing.T) {
	fs := newFakeSessions()
	m := tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: fs, Tasks: fakeTasks{fs}, Tickets: newFakeTickets(), Integrations: &fakeIntegrations{},
		Cwd: "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥"})
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(120, 40))
	waitAll(t, tm, "ESM-123")
	tm.Type("n")
	waitAll(t, tm, "New manual task")
	tm.Type("Plain")
	press(tm, tea.KeyEnter)
	waitAll(t, tm, "TERM")
	if frame := finalFrame(t, tm); strings.Contains(frame, "Workflow    ›") {
		t.Errorf("field shown:\n%s", frame)
	}
}
