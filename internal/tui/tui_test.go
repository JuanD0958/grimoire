package tui_test

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/onboarding"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

// fakeEnvs is an in-memory tui.Environments.
type fakeEnvs struct {
	mu       sync.Mutex
	envs     []environment.Environment
	last     string
	plan     environments.RegisterPlan
	approved *bool
}

func (f *fakeEnvs) List(context.Context) ([]environment.Environment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]environment.Environment(nil), f.envs...), nil
}

func (f *fakeEnvs) Resolve(context.Context, string) (environments.Resolution, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.envs {
		if e.ID == f.last {
			return environments.Resolution{Env: e, Source: environments.SourceLastUsed}, nil
		}
	}
	return environments.Resolution{}, nil
}

func (f *fakeEnvs) PlanRegister(context.Context, string) (environments.RegisterPlan, error) {
	return f.plan, nil
}

func (f *fakeEnvs) Register(_ context.Context, p environments.RegisterPlan, approve bool) (environment.Environment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.approved = &approve
	e := environment.Environment{ID: p.ID, Path: p.Path}
	f.envs = append(f.envs, e)
	f.last = e.ID
	return e, nil
}

func (f *fakeEnvs) Select(_ context.Context, id string) (environment.Environment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.envs {
		if e.ID == id {
			f.last = id
			return e, nil
		}
	}
	return environment.Environment{}, environment.ErrNotFound
}

func (f *fakeEnvs) Branch(context.Context, environment.Environment) (string, error) {
	return "main", nil
}

type fakeOnboarding struct{}

func (fakeOnboarding) CheckTools(context.Context) []onboarding.ToolCheck {
	return []onboarding.ToolCheck{
		{Name: "git", Found: true, Version: "2.50.1"},
		{Name: "agent", Found: true, Version: "9.9.9"},
	}
}

func newModel(envs *fakeEnvs) *tui.Model {
	return newModelWith(envs, newFakeSessions())
}

func newModelWith(envs *fakeEnvs, s *fakeSessions) *tui.Model {
	return newModelFull(envs, s, newFakeTickets(), &fakeIntegrations{})
}

func newModelFull(envs *fakeEnvs, s *fakeSessions, tk *fakeTickets, in *fakeIntegrations) *tui.Model {
	return newModelWF(envs, s, tk, in, newFakeWorkflows())
}

func newModelWF(envs *fakeEnvs, s *fakeSessions, tk *fakeTickets, in *fakeIntegrations, wf *fakeWorkflows) *tui.Model {
	return newModelWFC(envs, s, tk, in, wf, &fakeCreator{tasks: fakeTasks{s}})
}

func newModelWFC(envs *fakeEnvs, s *fakeSessions, tk *fakeTickets, in *fakeIntegrations, wf *fakeWorkflows, cr tui.Creator) *tui.Model {
	return tui.New(tui.Options{Envs: envs, Onboarding: fakeOnboarding{}, Sessions: s, Tasks: fakeTasks{s}, Tickets: tk, Integrations: in, Workflows: wf, Creator: cr,
		SkillPreview: func(e workflow.Effective, st workflow.Stage) string { return "SKILL " + st.Skill },
		Cwd:          "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥"})
}

func registered() *fakeEnvs {
	return &fakeEnvs{
		envs: []environment.Environment{{ID: "esm-api", Path: "/code/esm-api"}, {ID: "esm-web", Path: "/code/esm-web"}},
		last: "esm-api",
	}
}

func waitFor(t *testing.T, tm *teatest.TestModel, s string) {
	t.Helper()
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return bytes.Contains([]byte(ansi.Strip(string(b))), []byte(s))
	}, teatest.WithDuration(3*time.Second))
}

func finalFrame(t *testing.T, tm *teatest.TestModel) string {
	t.Helper()
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	fm := tm.FinalModel(t, teatest.WithFinalTimeout(3*time.Second))
	return ansi.Strip(fm.View().Content)
}

// assertFrame checks the frame is exactly w×h with no horizontal overflow.
func assertFrame(t *testing.T, frame string, w, h int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) != h {
		t.Errorf("frame has %d lines, want %d", len(lines), h)
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("line %d is %d cols wide (> %d): %q", i, lw, w, l)
		}
	}
}

// Acceptance 5: layouts at 3 sizes, plus the "too small" notice.
func TestMainLayoutGolden(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{200, 50}, {100, 30}, {70, 24}, {50, 15}} {
		t.Run(fmt.Sprintf("%dx%d", sz.w, sz.h), func(t *testing.T) {
			tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(sz.w, sz.h))
			if sz.w >= 60 {
				waitFor(t, tm, "esm-api")
			} else {
				waitFor(t, tm, "too small")
			}
			frame := finalFrame(t, tm)
			assertFrame(t, frame, sz.w, sz.h)
			golden.RequireEqual(t, []byte(frame))
		})
	}
}

func TestResizeRelayout(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(200, 50))
	waitFor(t, tm, "AI Development Command Center")
	tm.Send(tea.WindowSizeMsg{Width: 60, Height: 20})
	waitFor(t, tm, "No session selected")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 60, 20)
	if strings.Contains(frame, "Command Center") {
		t.Error("subtitle still shown at 60 cols")
	}
}

func TestHelpAndSwitcher(t *testing.T) {
	envs := registered()
	tm := teatest.NewTestModel(t, newModel(envs), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "esm-api")
	tm.Type("?")
	waitFor(t, tm, "Keys · NAV mode")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Type("e")
	waitFor(t, tm, "Register new")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	// The renderer only emits changed cells, so wait for the changed part.
	waitFor(t, tm, "web")
	frame := finalFrame(t, tm)
	if envs.last != "esm-web" || !strings.Contains(frame, "esm-web ⎇ main") {
		t.Errorf("last used = %q, header:\n%s", envs.last, strings.SplitN(frame, "\n", 2)[0])
	}
}

// Acceptance 1–2 (TUI side): onboarding → register → exclude approval prompt.
func TestOnboardingRegisterDeclineExclude(t *testing.T) {
	envs := &fakeEnvs{plan: environments.RegisterPlan{
		Path: "/code/esm-api", ID: "esm-api", Name: "esm-api", DefaultBranch: "main",
		ExcludeFile: "/code/esm-api/.git/info/exclude", NeedsExclude: true,
	}}
	tm := teatest.NewTestModel(t, newModel(envs), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "Environment id") // onboarding shows the plan for cwd
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Hide .grimoire/ from git?")
	tm.Type("n")
	waitFor(t, tm, "not excluded")
	frame := finalFrame(t, tm)
	if envs.approved == nil || *envs.approved {
		t.Errorf("approve = %v, want false", envs.approved)
	}
	if !strings.Contains(frame, "esm-api ⎇ main") {
		t.Errorf("header missing env/branch:\n%s", frame)
	}
}

func TestOnboardingApproveExclude(t *testing.T) {
	envs := &fakeEnvs{plan: environments.RegisterPlan{Path: "/r", ID: "r", NeedsExclude: true, ExcludeFile: "/r/.git/info/exclude"}}
	tm := teatest.NewTestModel(t, newModel(envs), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "Environment id")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Hide .grimoire/")
	tm.Type("y")
	waitFor(t, tm, "Registered r")
	_ = finalFrame(t, tm)
	if envs.approved == nil || !*envs.approved {
		t.Errorf("approve = %v, want true", envs.approved)
	}
}

// TERM mode: keys go to the PTY except the prefix chord; prefix esc → NAV.
func TestTermModeRouting(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // ESM-123 → preflight
	waitFor(t, tm, "Start ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // start
	waitFor(t, tm, "TERM")
	tm.Type("qe?") // single-letter NAV shortcuts must reach the PTY in TERM mode
	tm.Send(tea.PasteMsg{Content: "pasted"})
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	waitFor(t, tm, "NAV")
	tm.Type("q") // NAV again: q asks to confirm because a session is live
	waitFor(t, tm, "Quit Grimoire?")
	tm.Type("y")
	tm.WaitFinished(t, teatest.WithFinalTimeout(3*time.Second))
	if got := fs.typed(); got != "qe?" {
		t.Errorf("PTY got %q, want %q", got, "qe?")
	}
	if len(fs.pastes) != 1 || fs.pastes[0] != "pasted" {
		t.Errorf("pastes %v", fs.pastes)
	}
	if !fs.shutdown {
		t.Error("quit didn't shut sessions down")
	}
	if fs.size.Cols == 0 {
		t.Error("PTY never resized to the pane")
	}
}

func TestNewManualTask(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("n")
	waitFor(t, tm, "New manual task")
	tm.Type("Try things")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "LOCAL-9") || !strings.Contains(frame, "fake pty for") {
		t.Errorf("expected attached session for the manual task:\n%s", frame)
	}
}

func TestTicketFilterAndDetail(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-130")
	tm.Type("/pagination")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Description of ESM-130") // detail fetched for the only match
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Add retry policy") {
		t.Errorf("filter didn't hide ESM-123:\n%s", frame)
	}
}

// Import from old config → project picker → binding saved.
func TestImportLegacyThenBindProjects(t *testing.T) {
	tk := newFakeTickets()
	in := &fakeIntegrations{}
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitFor(t, tm, "Import Jira from old config")
	tm.Type("j") // "+ Add Jira" → "↓ Import"
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Import Jira from old config?")
	tm.Type("y")
	waitFor(t, tm, "Projects for esm-api")
	tm.Type(" ") // check ESM
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Saved ticket projects")
	_ = finalFrame(t, tm)
	if !in.imported || tk.source != "jira:work" || len(tk.bound) != 1 || tk.bound[0] != "ESM" {
		t.Errorf("imported=%v source=%q bound=%v", in.imported, tk.source, tk.bound)
	}
}

// Plan tab: run next stage (f) types the skill; approval gates the next one.
func TestPlanTabRunApprove(t *testing.T) {
	fs := newFakeSessions()
	wf := newFakeWorkflows()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Start ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Type("P") // prefix P → Plan tab
	waitFor(t, tm, "/grimoire:implement-plan")
	tm.Type("f") // research is next and ready → typed into the session
	waitFor(t, tm, "Running Research")

	// Pretend research and planning ran; planning now awaits approval.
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
	waitFor(t, tm, "Planning approved")
	frame := finalFrame(t, tm)
	if len(fs.typedTexts) != 1 || fs.typedTexts[0] != "/grimoire:research" {
		t.Errorf("typed %v", fs.typedTexts)
	}
	if len(wf.approved) != 1 || wf.approved[0] != "planning" {
		t.Errorf("approved %v", wf.approved)
	}
	_ = frame
}

func TestRunNextBlockedShowsReason(t *testing.T) {
	fs := newFakeSessions()
	wf := newFakeWorkflows()
	wf.mu.Lock()
	st := wf.st("ESM-123")
	st.Stages["research"].State = workflow.Done
	st.Stages["planning"].State = workflow.AwaitingApproval
	wf.mu.Unlock()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Start ESM-123")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
	tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Type("f") // planning awaits approval → f explains instead of running anything
	waitFor(t, tm, "awaiting approval")
	_ = finalFrame(t, tm)
	if len(fs.typedTexts) != 0 {
		t.Errorf("typed %v while blocked", fs.typedTexts)
	}
}

func TestWorkflowsTab(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Type("3")
	waitFor(t, tm, "SKILL research")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("j")
	waitFor(t, tm, "▌Planning") // the renderer only emits changed cells
	if frame := finalFrame(t, tm); !strings.Contains(frame, "SKILL plan") {
		t.Errorf("preview not updated:\n%s", frame)
	}
}
