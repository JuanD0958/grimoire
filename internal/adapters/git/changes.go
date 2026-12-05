package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

var (
	_ ports.Changes   = (*CLI)(nil)
	_ ports.Worktrees = (*CLI)(nil)
)

// runRaw is run without trimming (porcelain output starts with spaces).
func (g *CLI) runRaw(ctx context.Context, dir string, args ...string) ([]byte, error) {
	bin := g.Binary
	if bin == "" {
		bin = "git"
	}
	args = append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C", "GIT_TERMINAL_PROMPT=0")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("git %s: %s", strings.Join(args[2:], " "), msg)
	}
	return stdout.Bytes(), nil
}

// Status implements ports.Changes.
func (g *CLI) Status(ctx context.Context, dir string) ([]ports.FileChange, error) {
	out, err := g.runRaw(ctx, dir, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	var res []ports.FileChange
	fields := strings.Split(string(out), "\x00")
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if len(f) < 4 {
			continue
		}
		code, path := f[:2], f[3:]
		if code[0] == 'R' || code[0] == 'C' {
			i++ // the next field is the original path
		}
		res = append(res, ports.FileChange{Code: code, Path: path})
	}
	return res, nil
}

// resolveBase returns the first of base, origin/<base> or (for an
// origin/<x> base in a repo without that remote) <x> that is a commit.
func (g *CLI) resolveBase(ctx context.Context, dir, base string) string {
	if base == "" {
		return ""
	}
	cands := []string{base, "origin/" + base}
	if local, ok := strings.CutPrefix(base, "origin/"); ok {
		cands = []string{base, local}
	}
	for _, ref := range cands {
		if _, err := g.run(ctx, dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// DiffFromBase implements ports.Changes.
func (g *CLI) DiffFromBase(ctx context.Context, dir, base string) (string, string, error) {
	from := "HEAD"
	resolved := g.resolveBase(ctx, dir, base)
	if resolved != "" {
		mb, err := g.run(ctx, dir, "merge-base", resolved, "HEAD")
		if err != nil {
			return "", "", err
		}
		from = mb
	}
	out, err := g.runRaw(ctx, dir, "diff", "--no-color", "--no-ext-diff", from)
	if err != nil {
		return "", "", err
	}
	return string(out), resolved, nil
}

// BranchState implements ports.Changes.
func (g *CLI) BranchState(ctx context.Context, repo, branch, base string) (ports.BranchState, error) {
	var st ports.BranchState
	if _, err := g.run(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch); err != nil {
		return st, nil
	}
	st.Exists = true
	if up, err := g.run(ctx, repo, "rev-parse", "--abbrev-ref", branch+"@{upstream}"); err == nil {
		st.Upstream = up
	} else if _, err := g.run(ctx, repo, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+branch); err == nil {
		st.Upstream = "origin/" + branch
	}
	if st.Upstream != "" {
		if out, err := g.run(ctx, repo, "rev-list", "--left-right", "--count", branch+"..."+st.Upstream); err == nil {
			if f := strings.Fields(out); len(f) == 2 {
				st.Ahead, _ = strconv.Atoi(f[0])
				st.Behind, _ = strconv.Atoi(f[1])
			}
		}
	}
	st.Unmerged = -1
	if b := g.resolveBase(ctx, repo, base); b != "" {
		st.Base = b
		if out, err := g.run(ctx, repo, "rev-list", "--count", b+".."+branch); err == nil {
			st.Unmerged, _ = strconv.Atoi(out)
		}
	}
	return st, nil
}

// RemoveWorktree implements ports.Worktrees. A folder already deleted by
// hand is just pruned.
func (g *CLI) RemoveWorktree(ctx context.Context, repo, path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		_, err := g.run(ctx, repo, "worktree", "prune")
		return err
	}
	_, err := g.run(ctx, repo, "worktree", "remove", path)
	return err
}

// DeleteBranch implements ports.Worktrees.
func (g *CLI) DeleteBranch(ctx context.Context, repo, branch string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	_, err := g.run(ctx, repo, "branch", flag, "--", branch)
	return err
}
