// Package git implements ports.Git with the git CLI (not go-git: worktree
// behavior must match real git).
package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// CLI is the git CLI adapter.
type CLI struct {
	Binary string // defaults to "git"
	SSH    string // defaults to "ssh"; used to resolve host aliases in remotes
}

var _ ports.Git = (*CLI)(nil)

// New returns a CLI using git from PATH.
func New() *CLI { return &CLI{Binary: "git"} }

func (g *CLI) run(ctx context.Context, dir string, args ...string) (string, error) {
	bin := g.Binary
	if bin == "" {
		bin = "git"
	}
	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// Version returns e.g. "2.50.1".
func (g *CLI) Version(ctx context.Context) (string, error) {
	out, err := g.run(ctx, "", "--version")
	if err != nil {
		return "", err
	}
	// "git version 2.50.1 (Apple Git-155)"
	f := strings.Fields(out)
	if len(f) >= 3 {
		return f[2], nil
	}
	return out, nil
}

// RepoInfo resolves the working tree and main checkout containing path.
func (g *CLI) RepoInfo(ctx context.Context, path string) (ports.RepoInfo, error) {
	top, err := g.run(ctx, path, "rev-parse", "--show-toplevel")
	if err != nil {
		return ports.RepoInfo{}, err
	}
	common, err := g.commonDir(ctx, path)
	if err != nil {
		return ports.RepoInfo{}, err
	}
	main := top
	if filepath.Base(common) == ".git" {
		main = filepath.Dir(common)
	}
	top, main = realpath(top), realpath(main)
	return ports.RepoInfo{TopLevel: top, MainCheckout: main, IsWorktree: top != main}, nil
}

func (g *CLI) commonDir(ctx context.Context, path string) (string, error) {
	return g.run(ctx, path, "rev-parse", "--path-format=absolute", "--git-common-dir")
}

func realpath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// CurrentBranch returns the checked-out branch, or "HEAD@<sha>" when detached.
func (g *CLI) CurrentBranch(ctx context.Context, dir string) (string, error) {
	b, err := g.run(ctx, dir, "branch", "--show-current")
	if err != nil {
		return "", err
	}
	if b != "" {
		return b, nil
	}
	sha, err := g.run(ctx, dir, "rev-parse", "--short", "HEAD")
	if err != nil {
		return "", err
	}
	return "HEAD@" + sha, nil
}

// DefaultBranch returns origin's HEAD branch, else the current branch.
func (g *CLI) DefaultBranch(ctx context.Context, repo string) (string, error) {
	if ref, err := g.run(ctx, repo, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && ref != "" {
		return strings.TrimPrefix(ref, "origin/"), nil
	}
	return g.CurrentBranch(ctx, repo)
}

// InfoExcludePath returns <common-git-dir>/info/exclude (shared by worktrees).
func (g *CLI) InfoExcludePath(ctx context.Context, repo string) (string, error) {
	common, err := g.commonDir(ctx, repo)
	if err != nil {
		return "", err
	}
	return filepath.Join(common, "info", "exclude"), nil
}

// InfoExcludeHas reports whether info/exclude already contains pattern
// (with or without the trailing slash).
func (g *CLI) InfoExcludeHas(ctx context.Context, repo, pattern string) (bool, error) {
	p, err := g.InfoExcludePath(ctx, repo)
	if err != nil {
		return false, err
	}
	f, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	want := strings.TrimSuffix(strings.TrimPrefix(pattern, "/"), "/")
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.TrimSuffix(strings.TrimPrefix(line, "/"), "/") == want {
			return true, nil
		}
	}
	return false, sc.Err()
}

// AddInfoExclude appends pattern to info/exclude if it isn't there yet.
// This is the one approved write outside Grimoire's roots (security S6).
func (g *CLI) AddInfoExclude(ctx context.Context, repo, pattern string) error {
	has, err := g.InfoExcludeHas(ctx, repo, pattern)
	if err != nil || has {
		return err
	}
	p, err := g.InfoExcludePath(ctx, repo)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	existing, err := os.ReadFile(p)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	prefix := ""
	if len(existing) > 0 && existing[len(existing)-1] != '\n' {
		prefix = "\n"
	}
	_, err = f.WriteString(prefix + "# added by grimoire\n" + pattern + "\n")
	return err
}

// ValidBranch runs `git check-ref-format --branch`. That command expands
// shorthands such as @{-1} to the previous branch's name, so the name only
// counts as valid when git echoes it back unchanged.
func (g *CLI) ValidBranch(ctx context.Context, repo, name string) error {
	if name == "" || name == "@" || name == "HEAD" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid branch name %q", name)
	}
	out, err := g.run(ctx, repo, "check-ref-format", "--branch", name)
	if err != nil || out != name {
		return fmt.Errorf("invalid branch name %q", name)
	}
	return nil
}

// BranchExists reports whether refs/heads/<name> exists.
func (g *CLI) BranchExists(ctx context.Context, repo, name string) (bool, error) {
	if err := g.ValidBranch(ctx, repo, name); err != nil {
		return false, err
	}
	_, err := g.run(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+name)
	return err == nil, nil
}

// RemoteURL implements ports.Git: the fetch URL of remote name, "" when the
// repository has no such remote. An ssh host alias from ~/.ssh/config is
// replaced by the real host it points to (see resolveSSHAlias).
func (g *CLI) RemoteURL(ctx context.Context, repo, name string) (string, error) {
	u, err := g.run(ctx, repo, "remote", "get-url", "--", name)
	if err != nil && strings.Contains(err.Error(), "No such remote") {
		return "", nil
	}
	if err != nil {
		return u, err
	}
	return g.resolveSSHAlias(ctx, u), nil
}

// EnsureWorktree implements ports.Worktrees:
//   - an existing directory that is a worktree of repo is reused;
//   - an existing branch is checked out into a new worktree;
//   - otherwise a new branch is created from base (falling back to HEAD when
//     base doesn't resolve, e.g. a repo without an origin remote).
func (g *CLI) EnsureWorktree(ctx context.Context, req ports.WorktreeRequest) (bool, error) {
	if _, err := os.Stat(req.Path); err == nil {
		want, err := g.commonDir(ctx, req.Repo)
		if err != nil {
			return false, err
		}
		got, err := g.commonDir(ctx, req.Path)
		if err != nil || realpath(got) != realpath(want) {
			return false, fmt.Errorf("%s exists and is not a worktree of %s", req.Path, req.Repo)
		}
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(req.Path), 0o755); err != nil {
		return false, err
	}
	// A worktree folder deleted by hand stays registered and blocks `add`;
	// prune only drops entries whose directories are gone.
	if _, err := g.run(ctx, req.Repo, "worktree", "prune"); err != nil {
		return false, err
	}
	if _, err := g.run(ctx, req.Repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+req.Branch); err == nil {
		_, err := g.run(ctx, req.Repo, "worktree", "add", req.Path, req.Branch)
		return err == nil, err
	}
	base := req.Base
	if base == "" {
		base = "HEAD"
	}
	if _, err := g.run(ctx, req.Repo, "rev-parse", "--verify", "--quiet", base+"^{commit}"); err != nil {
		base = "HEAD"
	}
	_, err := g.run(ctx, req.Repo, "worktree", "add", "-b", req.Branch, req.Path, base)
	return err == nil, err
}
