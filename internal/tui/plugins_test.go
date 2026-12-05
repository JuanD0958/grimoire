package tui_test

import (
	"context"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/plugins"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/plugin"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

type fakePlugins struct {
	mu        sync.Mutex
	analyzed  int
	approvals []plugins.Approval
}

func (f *fakePlugins) Last(context.Context, environment.Environment) (plugin.Analysis, bool, error) {
	return plugin.Analysis{}, false, nil
}
func (f *fakePlugins) Analyze(context.Context, environment.Environment) (plugin.Analysis, error) {
	f.mu.Lock()
	f.analyzed++
	f.mu.Unlock()
	return plugin.Analysis{At: time.Now(), Profile: plugin.Profile{Signals: []plugin.Signal{{Name: "Go"}, {Name: "GitHub"}}},
		Recs: []plugin.Rec{
			{Plugin: plugin.Plugin{ID: "github@m", Name: "github", Category: "productivity", Description: "GitHub MCP server", Origin: "m: ./external_plugins/github"}, Score: 20,
				Reasons: []string{"GitHub: git remote on github.com; the plugin connects to it"}},
			{Plugin: plugin.Plugin{ID: "gopls-lsp@m", Name: "gopls-lsp", Description: "Go language server"}, Score: 10},
		},
		Installed: []plugin.Plugin{{ID: "guard@m", Name: "guard", Installed: true, Scope: "local"}}}, nil
}
func (f *fakePlugins) Inspect(_ context.Context, _ environment.Environment, id string) (plugin.Inspection, error) {
	in := plugin.Inspection{Plugin: plugin.Plugin{ID: id}, Complete: true}
	if id == "github@m" {
		in.MCP = []plugin.Server{{Name: "github", Kind: "http", Target: "https://api.githubcopilot.com/mcp/", Env: []string{"GITHUB_PERSONAL_ACCESS_TOKEN"}}}
		in.Hooks = []plugin.Hook{{Event: "PreToolUse", Matcher: "Bash", Command: "check.sh"}}
	}
	return in, nil
}
func (f *fakePlugins) InstallCommand(id, scope string) string {
	return "agent plugin install " + id + " --scope " + scope
}
func (f *fakePlugins) ScopeFile(env environment.Environment, scope string) string {
	return env.Path + "/settings." + scope + ".json"
}
func (f *fakePlugins) Install(_ context.Context, _ environment.Environment, a plugins.Approval) (string, error) {
	f.mu.Lock()
	f.approvals = append(f.approvals, a)
	f.mu.Unlock()
	return `{"success":true}`, nil
}

func pluginModel(fp *fakePlugins) *tui.Model {
	return tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: newFakeSessions(), Tasks: fakeTasks{newFakeSessions()},
		Tickets: newFakeTickets(), Integrations: &fakeIntegrations{}, Workflows: newFakeWorkflows(), Plugins: fp,
		SkillPreview: func(workflow.Effective, workflow.Stage) string { return "" },
		Cwd:          "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]"})
}

func TestPluginsAnalyzeInspectInstallLocal(t *testing.T) {
	fp := &fakePlugins{}
	tm := teatest.NewTestModel(t, pluginModel(fp), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Type("4")
	waitAll(t, tm, "RECOMMENDED", "github", "gopls-lsp", "INSTALLED", "This repo: Go, GitHub",
		"git remote on github.com", "MCP github", "GITHUB_PERSONAL_ACCESS_TOKEN", "PreToolUse(Bash) → check.sh", "Risk summary")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Install github", "local", "(default)", "Every repository on this machine")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter}) // local
	waitAll(t, tm, "agent plugin install github@m --scope local", "approve and install")
	tm.Type("y")
	waitAll(t, tm, "Installed at local scope")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 140, 44)
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if len(fp.approvals) != 1 || fp.approvals[0].Scope != "local" || fp.approvals[0].ID != "github@m" {
		t.Errorf("approvals %+v", fp.approvals)
	}
}

func TestPluginsProjectScopeNeedsSecondConfirmation(t *testing.T) {
	fp := &fakePlugins{}
	tm := teatest.NewTestModel(t, pluginModel(fp), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-123")
	tm.Type("4")
	waitAll(t, tm, "Risk summary")
	tm.Type("i")
	waitAll(t, tm, "Install github")
	tm.Type("j") // project
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "shared, committed file")
	tm.Type("n") // back to scope: nothing installed
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("y")
	waitAll(t, tm, "--scope project")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape}) // back out at the final step
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	_ = finalFrame(t, tm)
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if len(fp.approvals) != 0 {
		t.Errorf("installed without final approval: %+v", fp.approvals)
	}
}
