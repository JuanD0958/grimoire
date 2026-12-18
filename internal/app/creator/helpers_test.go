package creator_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/creator"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/ports"
)

type rt struct{}

func (rt) Name() string { return "agent" }
func (rt) Detect(context.Context) (ports.RuntimeInfo, error) {
	return ports.RuntimeInfo{Version: "9", Supported: true}, nil
}

type noLive struct{}

func (noLive) LiveFor(string, string) (string, bool) { return "", false }

type fixture struct {
	repo  string
	home  *fsstore.Home
	env   environment.Environment
	tasks *tasks.Service
	wf    *workflows.Service
	cr    *creator.Service
}

// newFixture builds real services over a temp home and git repo.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, err := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	if err := home.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	g := git.New()
	wtRoot := filepath.Join(base, "wt")
	envs := environments.New(g, home, wtRoot, nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, err := envs.Register(ctx, plan, false)
	if err != nil {
		t.Fatal(err)
	}
	ts := tasks.New(tasks.Deps{Git: g, Worktrees: g, Changes: g, Projects: home, Tasks: home, Sessions: home, Runtime: rt{}, Live: noLive{}}, wtRoot)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	wf := workflows.New(home, home, home, "juan", func() time.Time { return now }).WithInstaller(home)
	return &fixture{repo: repo, home: home, env: env, tasks: ts, wf: wf, cr: creator.New(ts, wf, home, home)}
}

// writeDraft writes a valid draft with the given stage ids into dir.
func writeDraft(t *testing.T, dir, id, body string, stages ...string) {
	t.Helper()
	put := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("workflow.yaml", fmt.Sprintf("version: 1\nid: %s\nname: Test flow\ndescription: A test flow.\nworkflow_version: 1.0.0\nstages: [%s]\n", id, strings.Join(stages, ", ")))
	for _, s := range stages {
		put("stages/"+s+"/stage.yaml", fmt.Sprintf("version: 1\nid: %s\nname: %s\nskill: %s\ndescription: Do the %s step.\noutputs: [%s.md]\n", s, s, s, s, s))
		put("stages/"+s+"/instructions.md", "Do the "+s+" step and write "+s+".md. "+body+"\n")
	}
}

func (f *fixture) taskDir(key string) string {
	return filepath.Join(f.repo, ".grimoire", "tasks", key)
}

func installReq(dir, id string) workflows.InstallRequest {
	return workflows.InstallRequest{DraftDir: dir, ID: id}
}

// approveInstall reviews the draft and approves the install stage with the
// hash it was shown, as the Plan tab does.
func (f *fixture) approveInstall(key string) (workflows.ApproveResult, error) {
	ctx := context.Background()
	r, err := f.wf.ReviewDraft(ctx, f.env, key)
	if err != nil {
		return workflows.ApproveResult{}, err
	}
	return f.wf.ApproveStage(ctx, f.env, key, "install", workflows.ApproveOptions{DraftHash: r.Hash})
}
