package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.invalid",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestChangesAndCleanup(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, wt := newRepo(t)

	if st, err := g.Status(ctx, wt); err != nil || len(st) != 0 {
		t.Fatalf("clean status: %v %v", st, err)
	}
	// One committed file, one modified-uncommitted, one untracked.
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(wt, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.go", "package a\n")
	gitIn(t, wt, "add", "a.go")
	gitIn(t, wt, "commit", "-q", "-m", "a")
	write("a.go", "package a\n\nfunc A() {}\n")
	write("new file.txt", "x\n")

	st, err := g.Status(ctx, wt)
	if err != nil || len(st) != 2 {
		t.Fatalf("status: %+v %v", st, err)
	}
	codes := map[string]string{}
	for _, c := range st {
		codes[c.Path] = c.Code
	}
	if codes["a.go"] != " M" || codes["new file.txt"] != "??" {
		t.Errorf("codes %v", codes)
	}

	diff, base, err := g.DiffFromBase(ctx, wt, "main")
	if err != nil || base != "main" || !strings.Contains(diff, "+func A() {}") || !strings.Contains(diff, "+package a") {
		t.Errorf("diff (%q, %v):\n%s", base, err, diff)
	}
	if _, base, _ := g.DiffFromBase(ctx, wt, "nope"); base != "" {
		t.Errorf("unresolved base %q", base)
	}

	bs, err := g.BranchState(ctx, repo, "task/t-1", "main")
	if err != nil || !bs.Exists || bs.Upstream != "" || bs.Unmerged != 1 || bs.Base != "main" {
		t.Errorf("branch state %+v %v", bs, err)
	}

	// A dirty worktree can't be removed; the branch can't be deleted while
	// checked out, and an unmerged branch needs force.
	if err := g.RemoveWorktree(ctx, repo, wt); err == nil {
		t.Error("removed a dirty worktree")
	}
	gitIn(t, wt, "checkout", "-q", "--", "a.go")
	if err := os.Remove(filepath.Join(wt, "new file.txt")); err != nil {
		t.Fatal(err)
	}
	if err := g.RemoveWorktree(ctx, repo, wt); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Error("worktree still there")
	}
	if err := g.DeleteBranch(ctx, repo, "task/t-1", false); err == nil {
		t.Error("deleted an unmerged branch without force")
	}
	if err := g.DeleteBranch(ctx, repo, "task/t-1", true); err != nil {
		t.Fatal(err)
	}
	if bs, _ := g.BranchState(ctx, repo, "task/t-1", "main"); bs.Exists {
		t.Error("branch still exists")
	}
	// Removing an already-gone worktree is a no-op prune.
	if err := g.RemoveWorktree(ctx, repo, wt); err != nil {
		t.Error(err)
	}
}
