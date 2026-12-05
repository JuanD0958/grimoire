package plugins_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/adapters/reposcan"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/plugins"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/plugin"
	"github.com/JuanD0958/grimoire/internal/ports"
)

type fakeMgr struct {
	installed map[string]string
}

func (f *fakeMgr) Catalog(context.Context, string) ([]plugin.Plugin, error) {
	cat := []plugin.Plugin{
		{ID: "gopls-lsp@m", Name: "gopls-lsp", Description: "Go language server"},
		{ID: "terraform@m", Name: "terraform", Description: "Terraform MCP"},
		{ID: "atlassian@m", Name: "atlassian", Description: "Jira and Confluence"},
	}
	for i := range cat {
		if sc, ok := f.installed[cat[i].ID]; ok {
			cat[i].Installed, cat[i].Scope = true, sc
		}
	}
	return cat, nil
}
func (f *fakeMgr) Inspect(_ context.Context, _, id string) (plugin.Inspection, error) {
	return plugin.Inspection{Plugin: plugin.Plugin{ID: id}, Complete: true}, nil
}
func (f *fakeMgr) InstallCommand(id, scope string) []string {
	return []string{"agent", "plugin", "install", id, "--scope", scope}
}
func (f *fakeMgr) ScopeFile(repo, scope string) string { return repo + "/" + scope + ".json" }
func (f *fakeMgr) Install(_ context.Context, _, id, scope string) (string, error) {
	f.installed[id] = scope
	return "ok", nil
}

func TestAnalyzeInstall(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	_, _ = home.Init()
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	_ = os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644)
	_ = os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644)
	envs := environments.New(git.New(), home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)
	proj, _ := home.LoadProject(repo)
	proj.Tickets.Source = "jira:work"
	_ = home.SaveProject(repo, proj)

	mgr := &fakeMgr{installed: map[string]string{}}
	svc := plugins.New(mgr, reposcan.Scanner{}, home, home, nil)
	if _, ok, _ := svc.Last(ctx, env); ok {
		t.Fatal("cached analysis before analyzing")
	}
	a, err := svc.Analyze(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range a.Recs {
		got = append(got, r.Plugin.Name)
	}
	if strings.Join(got, ",") != "atlassian,gopls-lsp" || !a.Profile.Has("Go") || !a.Profile.Has("Jira") {
		t.Fatalf("recs %v profile %+v", got, a.Profile.Signals)
	}
	if cached, ok, _ := svc.Last(ctx, env); !ok || len(cached.Recs) != 2 {
		t.Error("analysis not cached")
	}

	if _, err := svc.Install(ctx, env, plugins.Approval{}); !errors.Is(err, plugins.ErrNotApproved) {
		t.Errorf("unapproved: %v", err)
	}
	if _, err := svc.Install(ctx, env, plugins.Approval{ID: "gopls-lsp@m", Scope: ports.ScopeProject}); !errors.Is(err, plugins.ErrNotApproved) {
		t.Errorf("project scope without second confirmation: %v", err)
	}
	if _, err := svc.Install(ctx, env, plugins.Approval{ID: "gopls-lsp@m", Scope: ports.ScopeLocal}); err != nil {
		t.Fatal(err)
	}
	a, _, _ = svc.Last(ctx, env)
	if len(a.Installed) != 1 || a.Installed[0].Name != "gopls-lsp" || len(a.Recs) != 1 {
		t.Errorf("after install: installed %+v recs %+v", a.Installed, a.Recs)
	}
	if svc.InstallCommand("gopls-lsp@m", ports.ScopeLocal) != "agent plugin install gopls-lsp@m --scope local" {
		t.Error("command")
	}
}
