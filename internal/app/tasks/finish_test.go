package tasks_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/task"
)

type liveSet map[string]string

func (l liveSet) LiveFor(_, key string) (string, bool) { id, ok := l[key]; return id, ok }

func commit(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", name}, {"commit", "-q", "-m", name}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
}

func TestChangesContextFinish(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	_, _ = home.Init()
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	g := git.New()
	envs := environments.New(g, home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)
	live := liveSet{}
	svc := tasks.New(tasks.Deps{Git: g, Worktrees: g, Changes: g, Projects: home, Tasks: home, Sessions: home, Runtime: rt{}, Live: live}, filepath.Join(base, "wt"))

	tk, err := svc.CreateManual(ctx, env, "Add hello", "say hi")
	if err != nil {
		t.Fatal(err)
	}
	wt := tk.Worktree.Path
	commit(t, wt, "hello.go", "package hello\n")
	if err := os.WriteFile(filepath.Join(wt, "scratch.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	ch, err := svc.Changes(ctx, env, tk.Key)
	if err != nil || ch.Base != "main" || len(ch.Files) != 2 || ch.Files[0].Path != "hello.go" || ch.Files[0].Added != 1 || ch.Files[1].Path != "scratch.txt" || ch.Files[1].Status != "?" || ch.Totals != (tasks.ChangeTotals{Files: 2, Added: 2}) {
		t.Fatalf("changes: %+v %v", ch, err)
	}
	if ch.Branch.Unmerged != 1 || ch.Branch.Upstream != "" {
		t.Errorf("branch: %+v", ch.Branch)
	}

	c, err := svc.Context(ctx, env, tk.Key)
	if err != nil || !strings.Contains(c.TicketMD, "Add hello") || len(c.Memory) != 3 || !contains(c.Artifacts, "ticket.md") {
		t.Fatalf("context: %+v %v", c, err)
	}

	// A live session blocks finishing; a dirty worktree blocks removal.
	live[tk.Key] = "sess"
	if _, err := svc.Finish(ctx, env, tk.Key, tasks.FinishOptions{}); !errors.Is(err, tasks.ErrSessionRunning) {
		t.Errorf("live: %v", err)
	}
	delete(live, tk.Key)
	info, _ := svc.FinishInfo(ctx, env, tk.Key)
	if info.CanRemoveWorktree() || info.AtRisk() != 1 {
		t.Errorf("info: %+v risk %d", info, info.AtRisk())
	}
	if _, err := svc.Finish(ctx, env, tk.Key, tasks.FinishOptions{RemoveWorktree: true}); err == nil || !strings.Contains(err.Error(), "uncommitted") {
		t.Errorf("dirty removal: %v", err)
	}
	_ = os.Remove(filepath.Join(wt, "scratch.txt"))

	// Unmerged, unpushed branch: deleting needs Force.
	if _, err := svc.Finish(ctx, env, tk.Key, tasks.FinishOptions{RemoveWorktree: true, DeleteBranch: true}); err == nil || !strings.Contains(err.Error(), "unpushed") {
		t.Errorf("unforced delete: %v", err)
	}
	// The worktree went (that step succeeded before the branch check).
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Error("worktree should be removed")
	}
	got, err := svc.Finish(ctx, env, tk.Key, tasks.FinishOptions{RemoveWorktree: true, DeleteBranch: true, Force: true})
	if err != nil || !strings.Contains(got, "branch deleted") {
		t.Fatalf("finish: %q %v", got, err)
	}
	done, _ := home.GetTask(repo, tk.Key)
	if done.Status != task.Done {
		t.Errorf("status %s", done.Status)
	}
	if _, err := os.Stat(filepath.Join(repo, ".grimoire", "tasks", tk.Key, "ticket.md")); err != nil {
		t.Error("artifacts must be kept")
	}
	acts, _ := home.ReadActivity(repo, tk.Key)
	var kinds []string
	for _, a := range acts {
		kinds = append(kinds, string(a.Kind))
	}
	if got := strings.Join(kinds, ","); got != "task-created,worktree-removed,branch-deleted,finished" {
		t.Errorf("activity: %s", got)
	}
	ch, err = svc.Changes(ctx, env, tk.Key)
	if err != nil || !ch.Missing || ch.Branch.Exists {
		t.Errorf("after finish: %+v %v", ch, err)
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
