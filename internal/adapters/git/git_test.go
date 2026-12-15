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

func TestValidBranchAndExists(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, _ := newRepo(t)
	if _, err := g.run(ctx, repo, "checkout", "-q", "-b", "other"); err != nil {
		t.Fatal(err)
	}
	if _, err := g.run(ctx, repo, "checkout", "-q", "main"); err != nil { // @{-1} now resolves to "other"
		t.Fatal(err)
	}
	for _, n := range []string{"feat/x", "my-branch", "日本語"} {
		if err := g.ValidBranch(ctx, repo, n); err != nil {
			t.Errorf("%q rejected: %v", n, err)
		}
	}
	for _, n := range []string{"", "@{-1}", "-x", "a b", "a..b", "x.lock", "HEAD", "@"} {
		if err := g.ValidBranch(ctx, repo, n); err == nil {
			t.Errorf("%q accepted", n)
		}
	}
	if ok, err := g.BranchExists(ctx, repo, "task/t-1"); err != nil || !ok {
		t.Errorf("task/t-1: %v %v", ok, err)
	}
	if ok, err := g.BranchExists(ctx, repo, "nope"); err != nil || ok {
		t.Errorf("nope: %v %v", ok, err)
	}
	if _, err := g.BranchExists(ctx, repo, "@{-1}"); err == nil {
		t.Error("@{-1} accepted by BranchExists")
	}
}

func TestEnsureWorktreeCustomBranch(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, _ := newRepo(t)
	path := filepath.Join(filepath.Dir(repo), "wts", "env", "ESM-5")
	created, err := g.EnsureWorktree(ctx, ports.WorktreeRequest{Repo: repo, Path: path, Branch: "my/custom-name", Base: "main"})
	if err != nil || !created {
		t.Fatalf("%v %v", created, err)
	}
	if b, _ := g.CurrentBranch(ctx, path); b != "my/custom-name" {
		t.Errorf("branch %q", b)
	}
	if ok, _ := g.BranchExists(ctx, repo, "my/custom-name"); !ok {
		t.Error("branch not found")
	}
}

func TestRemoteURL(t *testing.T) {
	repo, wt := newRepo(t)
	g := &CLI{}
	ctx := context.Background()
	if u, err := g.RemoteURL(ctx, repo, "origin"); u != "" || err != nil {
		t.Errorf("missing origin: %q %v, want \"\" nil", u, err)
	}
	if _, err := g.RemoteURL(ctx, filepath.Join(repo, "nope"), "origin"); err == nil {
		t.Error("a path that isn't a repository should fail")
	}
	cmd := exec.Command("git", "remote", "add", "origin", "git@github.com:JuanD0958/grimoire.git")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for _, dir := range []string{repo, wt} {
		got, err := g.RemoteURL(ctx, dir, "origin")
		if err != nil || got != "git@github.com:JuanD0958/grimoire.git" {
			t.Errorf("%s: %q %v", dir, got, err)
		}
	}
}
