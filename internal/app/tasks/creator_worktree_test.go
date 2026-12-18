package tasks_test

import (
	"context"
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
)

// TestCreatorShapedTaskUsesThrowawayWorktree is the GRIMOIRE-54 spike: a
// ticketless task (what the workflow creator runs in) gets its own worktree
// outside the repo, its task folder lives in the repo's .grimoire/tasks, the
// repo root stays untouched, and finishing it removes the worktree and branch.
func TestCreatorShapedTaskUsesThrowawayWorktree(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	_, _ = home.Init()
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	g := git.New()
	wtRoot := filepath.Join(base, "wt")
	envs := environments.New(g, home, wtRoot, nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)
	svc := tasks.New(tasks.Deps{Git: g, Worktrees: g, Changes: g, Projects: home, Tasks: home, Sessions: home, Runtime: rt{}, Live: noLive{}}, wtRoot)

	tk, err := svc.CreateManual(ctx, env, "New workflow", "")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Key != "LOCAL-1" || tk.Title != "New workflow" {
		t.Fatalf("task: %+v", tk)
	}
	// The session cwd is the task's worktree: it exists, is outside the repo
	// root and is a registered git worktree on its own branch.
	if rel, err := filepath.Rel(repo, tk.Worktree.Path); err != nil || !strings.HasPrefix(rel, "..") {
		t.Errorf("worktree %s is inside the repo %s", tk.Worktree.Path, repo)
	}
	if st, err := os.Stat(tk.Worktree.Path); err != nil || !st.IsDir() {
		t.Fatalf("worktree missing: %v", err)
	}
	if out := gitOut(t, repo, "worktree", "list", "--porcelain"); !strings.Contains(out, tk.Worktree.Path) {
		t.Errorf("not a registered worktree:\n%s", out)
	}
	// The task folder is in the repo's .grimoire/tasks (not in the worktree).
	if err := home.WriteArtifact(repo, tk.Key, "reference/current/workflow.yaml", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, ".grimoire", "tasks", tk.Key, "reference", "current", "workflow.yaml")); err != nil {
		t.Errorf("nested artifact: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tk.Worktree.Path, ".grimoire", "tasks", tk.Key)); err == nil {
		t.Error("task folder must not be in the worktree")
	}
	// Neither the worktree nor the repo's tracked files changed.
	if out := gitOut(t, tk.Worktree.Path, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Errorf("worktree not clean:\n%s", out)
	}
	if out := gitOut(t, repo, "status", "--porcelain", "--untracked-files=no"); strings.TrimSpace(out) != "" {
		t.Errorf("repo root changed:\n%s", out)
	}
	// Finishing removes the worktree and the branch; the folder is kept.
	if _, err := svc.Finish(ctx, env, tk.Key, tasks.FinishOptions{RemoveWorktree: true, DeleteBranch: true, Force: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tk.Worktree.Path); !os.IsNotExist(err) {
		t.Error("worktree should be removed")
	}
	if out := gitOut(t, repo, "branch", "--list", tk.Worktree.Branch); strings.TrimSpace(out) != "" {
		t.Errorf("branch left: %s", out)
	}
	if _, err := os.Stat(filepath.Join(repo, ".grimoire", "tasks", tk.Key, "reference")); err != nil {
		t.Error("task folder must be kept")
	}
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}
