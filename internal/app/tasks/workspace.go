package tasks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// ChangeTotals sums the changed files of a branch.
type ChangeTotals struct {
	Files, Added, Removed int
	Unknown               int // files whose lines were not counted (not in Added or Removed)
}

// Changes is the Changes tab: the files changed on the task's branch against
// its base, without their content (see Service.FileView).
type Changes struct {
	Task    task.Task
	Missing bool // the worktree doesn't exist (finished or deleted)
	Files   []ports.ChangedFile
	Base    string // ref the changes are against ("" = only uncommitted changes)
	Totals  ChangeTotals
	Branch  ports.BranchState
}

// Changes returns the files changed in the task worktree against its base.
func (s *Service) Changes(ctx context.Context, env environment.Environment, key string) (Changes, error) {
	t, err := s.d.Tasks.GetTask(env.Path, key)
	if err != nil {
		return Changes{}, err
	}
	c := Changes{Task: t}
	if s.d.Changes == nil {
		return c, errors.New("changes are not available")
	}
	if bs, err := s.d.Changes.BranchState(ctx, env.Path, t.Worktree.Branch, t.Worktree.Base); err == nil {
		c.Branch = bs
	}
	if _, err := os.Stat(t.Worktree.Path); errors.Is(err, fs.ErrNotExist) {
		c.Missing = true
		return c, nil
	}
	if c.Files, c.Base, err = s.d.Changes.ChangedFiles(ctx, t.Worktree.Path, t.Worktree.Base); err != nil {
		return c, err
	}
	c.Totals = TotalsOf(c.Files)
	return c, nil
}

// FileView returns one changed file of the task whole (or only its changes,
// by mode), with its changes marked.
func (s *Service) FileView(ctx context.Context, env environment.Environment, key string, f ports.ChangedFile, mode ports.ViewMode) (ports.FileView, error) {
	t, err := s.d.Tasks.GetTask(env.Path, key)
	if err != nil {
		return ports.FileView{}, err
	}
	if s.d.Changes == nil {
		return ports.FileView{}, errors.New("changes are not available")
	}
	if _, err := os.Stat(t.Worktree.Path); errors.Is(err, fs.ErrNotExist) {
		return ports.FileView{}, errors.New("the worktree was removed")
	}
	return s.d.Changes.FileView(ctx, t.Worktree.Path, t.Worktree.Base, f, mode)
}

// Context is the Context tab's data (the launch command comes from the
// session manager).
type Context struct {
	Task      task.Task
	TaskDir   string
	TicketMD  string
	Artifacts []string // files in the task folder
	Memory    []string // memory files offered to sessions
}

// Context returns the task's details for the Context tab.
func (s *Service) Context(ctx context.Context, env environment.Environment, key string) (Context, error) {
	t, err := s.d.Tasks.GetTask(env.Path, key)
	if err != nil {
		return Context{}, err
	}
	c := Context{Task: t}
	if c.TaskDir, err = s.d.Tasks.TaskDir(env.Path, key); err != nil {
		return c, err
	}
	if b, err := s.d.Tasks.ReadArtifact(env.Path, key, "ticket.md"); err == nil {
		c.TicketMD = string(b)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return c, err
	}
	if c.Artifacts, err = s.d.Tasks.ListArtifacts(env.Path, key); err != nil {
		return c, err
	}
	if c.Memory, err = s.d.Projects.MemoryFiles(env.Path); err != nil {
		return c, err
	}
	return c, nil
}

// FinishInfo is what the finish dialog shows (J5).
type FinishInfo struct {
	Task           task.Task
	WorktreeExists bool
	Dirty          []ports.FileChange // uncommitted changes (block removal)
	Branch         ports.BranchState
	LiveSession    string // a running session that will be stopped
}

// CanRemoveWorktree reports whether the worktree may be removed.
func (f FinishInfo) CanRemoveWorktree() bool { return f.WorktreeExists && len(f.Dirty) == 0 }

// AtRisk reports how many commits would be lost by deleting the branch: not
// on base and not pushed (-1 = unknown base).
func (f FinishInfo) AtRisk() int {
	b := f.Branch
	switch {
	case !b.Exists:
		return 0
	case b.Upstream != "" && b.Ahead == 0:
		return 0 // everything is pushed
	case b.Unmerged < 0:
		return -1
	case b.Upstream != "":
		return min(b.Ahead, b.Unmerged)
	}
	return b.Unmerged
}

// FinishInfo gathers the state the finish dialog needs.
func (s *Service) FinishInfo(ctx context.Context, env environment.Environment, key string) (FinishInfo, error) {
	t, err := s.d.Tasks.GetTask(env.Path, key)
	if err != nil {
		return FinishInfo{}, err
	}
	f := FinishInfo{Task: t}
	if s.d.Live != nil {
		f.LiveSession, _ = s.d.Live.LiveFor(env.ID, key)
	}
	if s.d.Changes == nil {
		return f, errors.New("git changes are not available")
	}
	if f.Branch, err = s.d.Changes.BranchState(ctx, env.Path, t.Worktree.Branch, t.Worktree.Base); err != nil {
		return f, err
	}
	if _, err := os.Stat(t.Worktree.Path); err == nil {
		f.WorktreeExists = true
		if f.Dirty, err = s.d.Changes.Status(ctx, t.Worktree.Path); err != nil {
			return f, err
		}
	}
	return f, nil
}

// FinishOptions selects the cleanup (each needs its own confirmation in the UI).
type FinishOptions struct {
	RemoveWorktree bool
	DeleteBranch   bool
	// Force deletes a branch that isn't merged (the user confirmed losing it).
	Force bool
}

// ErrSessionRunning is returned when a task with a live session is finished.
var ErrSessionRunning = errors.New("stop the task's session first")

// Finish marks the task done and optionally removes its worktree and branch.
// The worktree is only removed when clean (re-checked here); the branch only
// after the worktree is gone. Artifacts are always kept.
func (s *Service) Finish(ctx context.Context, env environment.Environment, key string, o FinishOptions) (string, error) {
	info, err := s.FinishInfo(ctx, env, key)
	if err != nil {
		return "", err
	}
	if info.LiveSession != "" {
		return "", ErrSessionRunning
	}
	t := info.Task
	var did []string
	if o.RemoveWorktree && info.WorktreeExists {
		if len(info.Dirty) > 0 {
			return "", fmt.Errorf("%s has %d uncommitted change(s); commit or stash them first", t.Worktree.Path, len(info.Dirty))
		}
		if err := s.d.Worktrees.RemoveWorktree(ctx, env.Path, t.Worktree.Path); err != nil {
			return "", err
		}
		s.record(env, key, task.ActWorktreeRemoved, t.Worktree.Path)
		did = append(did, "worktree removed")
	}
	if o.DeleteBranch && info.Branch.Exists {
		if o.RemoveWorktree || !info.WorktreeExists {
			if risk := info.AtRisk(); risk != 0 && !o.Force {
				return "", fmt.Errorf("branch %s has unpushed commits that aren't on %s", t.Worktree.Branch, cmp.Or(info.Branch.Base, t.Worktree.Base))
			}
			if err := s.d.Worktrees.DeleteBranch(ctx, env.Path, t.Worktree.Branch, true); err != nil {
				return strings.Join(did, ", "), err
			}
			s.record(env, key, task.ActBranchDeleted, t.Worktree.Branch)
			did = append(did, "branch deleted")
		}
	}
	t.Status = task.Done
	if err := s.d.Tasks.SaveTask(env.Path, t); err != nil {
		return strings.Join(did, ", "), err
	}
	s.record(env, key, task.ActFinished, strings.Join(did, ", "))
	return strings.Join(append([]string{"marked done"}, did...), ", "), nil
}

// record appends to the task's activity log (best effort).
func (s *Service) record(env environment.Environment, key string, kind task.ActivityKind, detail string) {
	_ = s.d.Tasks.AppendActivity(env.Path, key, task.ActivityEntry{At: s.d.Now().UTC(), Kind: kind, Detail: detail})
}

// ErrNoCodeHost means pull request status isn't configured.
var ErrNoCodeHost = errors.New("pull request status isn't available")

// PullRequest returns the task branch's pull request (nil when there's none).
func (s *Service) PullRequest(ctx context.Context, env environment.Environment, key string) (*ports.PullRequest, error) {
	if s.d.CodeHost == nil {
		return nil, ErrNoCodeHost
	}
	t, err := s.d.Tasks.GetTask(env.Path, key)
	if err != nil {
		return nil, err
	}
	dir := env.Path // any checkout works; the worktree may be gone
	return s.d.CodeHost.PullRequestFor(ctx, dir, t.Worktree.Branch)
}
