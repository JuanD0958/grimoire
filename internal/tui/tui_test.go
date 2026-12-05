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
	return tui.New(tui.Options{Envs: envs, Onboarding: fakeOnboarding{}, Sessions: s, Cwd: "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]"})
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
	waitFor(t, tm, "LOCAL-1")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // open LOCAL-1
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

func TestNewScratchTask(t *testing.T) {
	fs := newFakeSessions()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("n")
	waitFor(t, tm, "New scratch task")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyTab})
	tm.Type("Try things")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Try things")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "TERM") || !strings.Contains(frame, "fake pty for") {
		t.Errorf("expected attached session in TERM mode:\n%s", frame)
	}
}
