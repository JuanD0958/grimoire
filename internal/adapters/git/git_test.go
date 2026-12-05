package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// newRepo creates a repo with one commit on main and a linked worktree.
func newRepo(t *testing.T) (repo, wt string) {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	repo = filepath.Join(base, "repo")
	wt = filepath.Join(base, "wt", "T-1")
	run := func(dir string, args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	run(repo, "init", "-q", "-b", "main")
	run(repo, "commit", "-q", "--allow-empty", "-m", "init")
	run(repo, "worktree", "add", "-q", "-b", "task/t-1", wt)
	return repo, wt
}

func TestRepoInfoAndBranches(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, wt := newRepo(t)

	info, err := g.RepoInfo(ctx, repo)
	if err != nil || info.MainCheckout != repo || info.IsWorktree {
		t.Errorf("main: %+v %v", info, err)
	}
	info, err = g.RepoInfo(ctx, wt)
	if err != nil || info.MainCheckout != repo || info.TopLevel != wt || !info.IsWorktree {
		t.Errorf("worktree: %+v %v", info, err)
	}
	if _, err := g.RepoInfo(ctx, t.TempDir()); err == nil {
		t.Error("non-repo accepted")
	}
	if b, _ := g.CurrentBranch(ctx, wt); b != "task/t-1" {
		t.Errorf("branch %q", b)
	}
	if b, _ := g.DefaultBranch(ctx, repo); b != "main" {
		t.Errorf("default branch %q", b)
	}
	if v, err := g.Version(ctx); err != nil || v == "" {
		t.Errorf("version %q %v", v, err)
	}
}

func TestInfoExclude(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, wt := newRepo(t)
	if has, _ := g.InfoExcludeHas(ctx, repo, ".grimoire/"); has {
		t.Fatal("already excluded")
	}
	// Adding from a worktree must write the shared (common dir) exclude file.
	if err := g.AddInfoExclude(ctx, wt, ".grimoire/"); err != nil {
		t.Fatal(err)
	}
	if err := g.AddInfoExclude(ctx, repo, ".grimoire/"); err != nil { // idempotent
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(repo, ".git", "info", "exclude"))
	if strings.Count(string(b), ".grimoire/") != 1 {
		t.Errorf("exclude file:\n%s", b)
	}
	if has, _ := g.InfoExcludeHas(ctx, repo, "/.grimoire"); !has {
		t.Error("pattern variants not recognized")
	}
	if _, err := os.Stat(filepath.Join(repo, ".gitignore")); !os.IsNotExist(err) {
		t.Error(".gitignore was touched")
	}
}

func TestEnsureWorktree(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, _ := newRepo(t)
	path := filepath.Join(filepath.Dir(repo), "wts", "env", "LOCAL-1")
	req := ports.WorktreeRequest{Repo: repo, Path: path, Branch: "task/local-1", Base: "origin/main"} // no origin → HEAD
	created, err := g.EnsureWorktree(ctx, req)
	if err != nil || !created {
		t.Fatalf("create: %v %v", created, err)
	}
	if b, _ := g.CurrentBranch(ctx, path); b != "task/local-1" {
		t.Errorf("branch %q", b)
	}
	if created, err := g.EnsureWorktree(ctx, req); err != nil || created {
		t.Errorf("reuse: %v %v", created, err)
	}
	// Existing branch, new path.
	if _, err := g.run(ctx, repo, "worktree", "remove", path); err != nil {
		t.Fatal(err)
	}
	if created, err := g.EnsureWorktree(ctx, req); err != nil || !created {
		t.Errorf("existing branch: %v %v", created, err)
	}
	// A non-worktree directory in the way is an error.
	other := filepath.Join(filepath.Dir(repo), "plain")
	_ = os.MkdirAll(other, 0o755)
	if _, err := g.EnsureWorktree(ctx, ports.WorktreeRequest{Repo: repo, Path: other, Branch: "x"}); err == nil {
		t.Error("plain dir accepted")
	}
}
