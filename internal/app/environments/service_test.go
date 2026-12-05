package environments_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
)

type fixture struct {
	svc          *environments.Service
	home         *fsstore.Home
	base         string
	worktreeRoot string
}

func setup(t *testing.T) fixture {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	home, err := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	wtRoot := filepath.Join(base, ".grimoire", "worktrees")
	now := func() time.Time { return time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC) }
	return fixture{svc: environments.New(git.New(), home, wtRoot, now), home: home, base: base, worktreeRoot: wtRoot}
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func (f fixture) repo(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(f.base, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	gitRun(t, p, "init", "-q", "-b", "main")
	gitRun(t, p, "commit", "-q", "--allow-empty", "-m", "init")
	return p
}

func TestRegisterExcludeOnlyWhenApproved(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	declined := f.repo(t, "Declined Repo")
	approved := f.repo(t, "approved")

	plan, err := f.svc.PlanRegister(ctx, declined)
	if err != nil {
		t.Fatal(err)
	}
	if plan.ID != "declined-repo" || !plan.NeedsExclude || plan.DefaultBranch != "main" {
		t.Errorf("plan: %+v", plan)
	}
	if _, err := f.svc.Register(ctx, plan, false); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(declined, ".git", "info", "exclude")); strings.Contains(string(b), ".grimoire") {
		t.Error("exclude written without approval")
	}

	plan, _ = f.svc.PlanRegister(ctx, approved)
	if _, err := f.svc.Register(ctx, plan, true); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(approved, ".git", "info", "exclude")); !strings.Contains(string(b), ".grimoire/") {
		t.Error("exclude missing after approval")
	}
	for _, r := range []string{declined, approved} {
		if _, err := os.Stat(filepath.Join(r, ".gitignore")); !os.IsNotExist(err) {
			t.Errorf("%s: .gitignore touched", r)
		}
		if _, err := os.Stat(filepath.Join(r, ".grimoire", "project.yaml")); err != nil {
			t.Errorf("%s: project.yaml missing", r)
		}
	}
	reg, _ := f.home.LoadRegistry()
	if len(reg.Environments) != 2 || reg.LastUsed != "approved" {
		t.Errorf("registry: %+v", reg)
	}
}

func TestRegisterTwiceRejected(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	r := f.repo(t, "api")
	plan, _ := f.svc.PlanRegister(ctx, r)
	if _, err := f.svc.Register(ctx, plan, false); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(r, "sub")
	_ = os.MkdirAll(sub, 0o755)
	for _, p := range []string{r, sub} {
		_, err := f.svc.PlanRegister(ctx, p)
		if !errors.Is(err, environment.ErrAlreadyRegistered) || !strings.Contains(err.Error(), `"api"`) {
			t.Errorf("PlanRegister(%s) = %v", p, err)
		}
	}
	// Registering from inside a worktree resolves to the main checkout.
	wt := filepath.Join(f.base, "elsewhere-wt")
	gitRun(t, r, "worktree", "add", "-q", "-b", "x", wt)
	if _, err := f.svc.PlanRegister(ctx, wt); !errors.Is(err, environment.ErrAlreadyRegistered) {
		t.Errorf("worktree path: %v", err)
	}
	if _, err := f.svc.PlanRegister(ctx, f.base); !errors.Is(err, environments.ErrNotARepo) {
		t.Errorf("non-repo: %v", err)
	}
}

func TestResolveCwdThenLastUsed(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	api, web := f.repo(t, "api"), f.repo(t, "web")
	for _, r := range []string{api, web} {
		plan, _ := f.svc.PlanRegister(ctx, r)
		if _, err := f.svc.Register(ctx, plan, false); err != nil {
			t.Fatal(err)
		}
	}
	// Last registered (web) is last-used; running inside api selects api.
	res, err := f.svc.Resolve(ctx, api)
	if err != nil || res.Env.ID != "api" || res.Source != environments.SourceCwd {
		t.Fatalf("cwd: %+v %v", res, err)
	}
	// Elsewhere → last-used, which is now api.
	res, _ = f.svc.Resolve(ctx, f.base)
	if res.Env.ID != "api" || res.Source != environments.SourceLastUsed {
		t.Errorf("elsewhere: %+v", res)
	}
	// Task worktree under worktree_root/<env-id>/ resolves to its env.
	wt := filepath.Join(f.worktreeRoot, "web", "WEB-1")
	_ = os.MkdirAll(filepath.Dir(wt), 0o755)
	gitRun(t, web, "worktree", "add", "-q", "-b", "web-1", wt)
	res, _ = f.svc.Resolve(ctx, wt)
	if res.Env.ID != "web" || res.Source != environments.SourceCwd {
		t.Errorf("worktree: %+v", res)
	}
	// Select changes last-used.
	if _, err := f.svc.Select(ctx, "api"); err != nil {
		t.Fatal(err)
	}
	if res, _ = f.svc.Resolve(ctx, f.base); res.Env.ID != "api" {
		t.Errorf("after select: %+v", res)
	}
}
