package tui_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

// busyModel is newModelFull with a short elapsed-time delay and tick.
func busyModel(s *fakeSessions, in *fakeIntegrations, delay time.Duration) *tui.Model {
	return tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: s, Tasks: fakeTasks{s},
		Tickets: newFakeTickets(), Integrations: in, Workflows: newFakeWorkflows(), Creator: &fakeCreator{tasks: fakeTasks{s}},
		SkillPreview: func(workflow.Effective, workflow.Stage) string { return "" },
		Cwd:          "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥",
		BusyDelay: delay, BusyTick: 10 * time.Millisecond})
}

func key(code rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code} }

func startBusyPreflight(t *testing.T) (*teatest.TestModel, *fakeSessions) {
	t.Helper()
	fs := newFakeSessions()
	fs.preflightHold = make(chan struct{})
	tm := teatest.NewTestModel(t, busyModel(fs, &fakeIntegrations{}, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking ESM-123", "esc cancel")
	return tm, fs
}

// R1.S1, R1.S2: q during busy opens the quit confirm; y cancels the action and quits.
func TestQuitDuringBusy(t *testing.T) {
	tm, fs := startBusyPreflight(t)
	tm.Type("q")
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("y")
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
	fs.mu.Lock()
	ctx := fs.preflightCtx
	fs.mu.Unlock()
	if ctx == nil || ctx.Err() == nil {
		t.Error("quitting did not cancel the running action")
	}
	if !fs.shutdown {
		t.Error("sessions were not shut down")
	}
	// Review F4: the cancelled action must not surface as an error or a dialog.
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second))
	frame := ansi.Strip(fm.View().Content)
	if strings.Contains(frame, "context canceled") || strings.Contains(frame, "Start ESM-123") {
		t.Errorf("quit during a check left output behind:\n%s", frame)
	}
}

// R1.S4: declining keeps the action running.
func TestQuitDeclinedKeepsBusy(t *testing.T) {
	tm, fs := startBusyPreflight(t)
	tm.Type("q")
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("n")
	close(fs.preflightHold) // the action finishes normally
	waitFor(t, tm, "Start ESM-123")
	_ = finalFrame(t, tm)
}

// R2.S1, R2.S2, R4.S2: Esc cancels a cancellable action; the label shows the hint after the delay.
func TestEscCancelsAction(t *testing.T) {
	tm, _ := startBusyPreflight(t)
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "Cancelled Checking ESM-123")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Start ESM-123") {
		t.Error("the cancelled check opened the preflight dialog")
	}
	if strings.Contains(frame, "Cancelling") {
		t.Error("busy label still shown")
	}
}

// R4.S1: no elapsed text before the delay.
func TestNoElapsedBeforeDelay(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightHold = make(chan struct{})
	tm := teatest.NewTestModel(t, busyModel(fs, &fakeIntegrations{}, time.Hour), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Send(key(tea.KeyEnter))
	waitFor(t, tm, "Checking ESM-123")
	time.Sleep(60 * time.Millisecond)
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "esc cancel") {
		t.Errorf("hint shown before the delay:\n%s", frame)
	}
}

func startBusyStart(t *testing.T) (*teatest.TestModel, *fakeSessions) {
	t.Helper()
	fs := newFakeSessions()
	fs.startHold = make(chan struct{})
	tm := teatest.NewTestModel(t, busyModel(fs, &fakeIntegrations{}, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Send(key(tea.KeyEnter))
	waitFor(t, tm, "Start ESM-123")
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Starting ESM-123", "q quit")
	return tm, fs
}

// R3.S1, R4.S3: Esc on a non-cancellable action says so and the action keeps running.
func TestEscOnNonCancellable(t *testing.T) {
	tm, fs := startBusyStart(t)
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "can't be cancelled safely")
	close(fs.startHold)
	waitFor(t, tm, "TERM") // the session still opened
	_ = finalFrame(t, tm)
}

// R1.S3: the quit confirm warns about a non-cancellable action and still quits.
func TestQuitDuringNonCancellable(t *testing.T) {
	tm, fs := startBusyStart(t)
	defer close(fs.startHold)
	tm.Type("q")
	waitFor(t, tm, "can't be cancelled")
	tm.Type("y")
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

func openGitHubForm(t *testing.T, tm *teatest.TestModel) {
	t.Helper()
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "+ Add GitHub")
	tm.Type("jjjj")
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Add GitHub Issues", "Connection name")
}

// R6.S1, R6.S2, R5.S1: a second Enter is ignored, Esc cancels and keeps the form, nothing is saved.
func TestFormBusyEnterAndEsc(t *testing.T) {
	fs := newFakeSessions()
	in := &fakeIntegrations{ghHold: make(chan struct{}), ghHonorCtx: true}
	tm := teatest.NewTestModel(t, busyModel(fs, in, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	openGitHubForm(t, tm)
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking the gh login", "esc cancel")
	tm.Send(key(tea.KeyEnter)) // second submit: ignored
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "Cancelled Checking the gh login")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "Add GitHub Issues") {
		t.Errorf("the form closed on Esc while busy:\n%s", frame)
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.ghCalls != 1 {
		t.Errorf("AddGitHub called %d times, want 1", in.ghCalls)
	}
	if len(in.cfg.GitHub) != 0 {
		t.Error("a cancelled add saved an integration")
	}
}

// R2.S3: an action that finishes after Esc is handled as a success.
func TestLateSuccessAfterEsc(t *testing.T) {
	fs := newFakeSessions()
	in := &fakeIntegrations{ghHold: make(chan struct{})} // ignores its context
	tm := teatest.NewTestModel(t, busyModel(fs, in, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	openGitHubForm(t, tm)
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking the gh login", "esc cancel")
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "ancelling")
	close(in.ghHold)
	waitFor(t, tm, "Tickets now come from github:github")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Cancelled") {
		t.Error("a successful result was reported as cancelled")
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if _, ok := in.cfg.FindGitHub("github"); !ok {
		t.Error("late success was not applied")
	}
}

// R2.S5: a call that ignores its context keeps "Cancelling…", and q still quits.
func TestQuitWhileCancelling(t *testing.T) {
	fs := newFakeSessions()
	in := &fakeIntegrations{ghHold: make(chan struct{})}
	defer close(in.ghHold)
	tm := teatest.NewTestModel(t, busyModel(fs, in, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	openGitHubForm(t, tm)
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking the gh login", "esc cancel")
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "ancelling")
	tm.Send(key(tea.KeyEscape))                           // repeated Esc: ignored
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}) // q would type into the form
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("y")
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
}

// R4.S4: elapsed time format.
func TestFormatElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		4 * time.Second:                      "4s",
		59 * time.Second:                     "59s",
		65 * time.Second:                     "1m05s",
		10*time.Minute + 3*time.Second:       "10m03s",
		2*time.Second + 900*time.Millisecond: "2s",
	} {
		if got := tui.FormatElapsed(d); got != want {
			t.Errorf("FormatElapsed(%v) = %q, want %q", d, got, want)
		}
	}
}

// R1.S4b: ctrl+c opens the quit confirm over a busy form; n returns to the form; q types into the field.
func TestQuitConfirmOverBusyForm(t *testing.T) {
	fs := newFakeSessions()
	in := &fakeIntegrations{ghHold: make(chan struct{}), ghHonorCtx: true}
	tm := teatest.NewTestModel(t, busyModel(fs, in, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	openGitHubForm(t, tm)
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking the gh login", "esc cancel")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("n")
	tm.Type("q") // R6.S3: typing is still accepted while busy
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "Cancelled Checking the gh login")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "Add GitHub Issues") {
		t.Errorf("declining the quit did not return to the form:\n%s", frame)
	}
	if !strings.Contains(frame, "githubq") {
		t.Errorf("q was not typed into the field:\n%s", frame)
	}
}

// R2.S4: another error after Esc is shown as that error.
func TestOtherErrorAfterEsc(t *testing.T) {
	fs := newFakeSessions()
	in := &fakeIntegrations{ghHold: make(chan struct{}), ghErr: fmt.Errorf("gh exploded")}
	tm := teatest.NewTestModel(t, busyModel(fs, in, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	openGitHubForm(t, tm)
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking the gh login", "esc cancel")
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "ancelling")
	close(in.ghHold)
	waitFor(t, tm, "gh exploded")
	if frame := finalFrame(t, tm); strings.Contains(frame, "Cancelled") {
		t.Error("a real error was reported as cancelled")
	}
}

// R3.S2: cancelling one action does not affect the next.
func TestCancelDoesNotAffectNextAction(t *testing.T) {
	tm, fs := startBusyPreflight(t)
	tm.Send(key(tea.KeyEscape))
	waitFor(t, tm, "Cancelled Checking ESM-123")
	close(fs.preflightHold) // later checks return at once
	tm.Send(key(tea.KeyEnter))
	waitFor(t, tm, "Start ESM-123")
	_ = finalFrame(t, tm)
}

// R1.S5: while the sessions are stopping, q opens nothing and the quit completes.
func TestQuitIgnoredWhileShuttingDown(t *testing.T) {
	fs := newFakeSessions()
	fs.shutdownHold = make(chan struct{})
	tm := teatest.NewTestModel(t, busyModel(fs, &fakeIntegrations{}, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("q") // no live session: quits without a confirm
	waitFor(t, tm, "Stopping sessions")
	tm.Type("q")
	time.Sleep(50 * time.Millisecond) // let the key be handled while Shutdown still blocks
	close(fs.shutdownHold)
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
	// The final model still holds any modal the second q would have opened.
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second))
	if frame := ansi.Strip(fm.View().Content); strings.Contains(frame, "Quit Grimoire?") {
		t.Errorf("q during shutdown opened the quit confirm:\n%s", frame)
	}
}

// Review F1: a quit confirm closed by the finished action must not leave the
// form it covered to be restored by a later confirm.
func TestStaleQuitBackDoesNotReopenForm(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{{ID: "00000000-0000-4000-8000-000000000000", EnvID: "esm-api", TaskKey: "LOCAL-1", State: session.Running, Live: true}}
	in := &fakeIntegrations{ghHold: make(chan struct{}), ghHonorCtx: true}
	tm := teatest.NewTestModel(t, busyModel(fs, in, 20*time.Millisecond), teatest.WithInitialTermSize(120, 40))
	openGitHubForm(t, tm)
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking the gh login", "esc cancel")
	tm.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	waitFor(t, tm, "Quit Grimoire?")
	close(in.ghHold) // the action succeeds and closes the form and the confirm
	waitFor(t, tm, "Tickets now come from github:github")
	tm.Type("q")
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("n")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Add GitHub Issues") || strings.Contains(frame, "Quit Grimoire?") {
		t.Errorf("declining the quit reopened a form:\n%s", frame)
	}
}

// R4.S6: the busy label fits a narrow terminal.
func TestBusyLabelNarrow(t *testing.T) {
	fs := newFakeSessions()
	fs.preflightHold = make(chan struct{})
	tm := teatest.NewTestModel(t, busyModel(fs, &fakeIntegrations{}, 20*time.Millisecond), teatest.WithInitialTermSize(60, 20))
	waitFor(t, tm, "ESM-123")
	tm.Send(key(tea.KeyEnter))
	waitAll(t, tm, "Checking ESM-123", "esc cancel")
	assertFrame(t, finalFrame(t, tm), 60, 20)
}
