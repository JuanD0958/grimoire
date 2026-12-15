// Package task holds the Task entity (one ticket in one environment). Pure.
// M2 has the minimal shape needed for sessions; M3/M4 extend it.
package task

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// Version is the schema version of task.yaml.
const Version = 1

// Status is the task lifecycle.
type Status string

// Task statuses.
const (
	New       Status = "new"
	Active    Status = "active"
	Paused    Status = "paused"
	Done      Status = "done"
	Abandoned Status = "abandoned"
)

// Worktree is the task's git worktree and branch.
type Worktree struct {
	Path   string `yaml:"path"`
	Branch string `yaml:"branch"`
	Base   string `yaml:"base"`
}

// Task is task.yaml.
type Task struct {
	Version     int       `yaml:"version"`
	Key         string    `yaml:"key"`
	Source      string    `yaml:"source"`
	Title       string    `yaml:"title"`
	IssueType   string    `yaml:"issue_type,omitempty"` // tracker type (Bug, Story, Spike…); picks the workflow
	Status      Status    `yaml:"status"`
	CreatedAt   time.Time `yaml:"created_at"`
	Worktree    Worktree  `yaml:"worktree"`
	LastSession string    `yaml:"last_session,omitempty"`
	// Workflow is the task's stage state (M4). Owned by Grimoire.
	Workflow *workflow.TaskState `yaml:"workflow,omitempty"`
}

var keyPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]*-[0-9]+$`)

// ValidKey reports whether key is a tracker-style key safe for paths (ESM-123).
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// ErrInvalidKey is returned for keys that don't match ValidKey.
type ErrInvalidKey struct{ Key string }

func (e ErrInvalidKey) Error() string {
	return fmt.Sprintf("invalid task key %q (expected e.g. ESM-123 or LOCAL-1)", e.Key)
}

// TitleSlug makes an ASCII branch-safe slug of at most 40 chars from a title.
func TitleSlug(title string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(title) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if b.Len() > 0 && !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	return s
}

// BranchName is <prefix><key-lower>[-<slug>], e.g. feat/esm-123-add-retry.
func BranchName(prefix, key, title string) string {
	name := prefix + strings.ToLower(key)
	if s := TitleSlug(title); s != "" {
		name += "-" + s
	}
	return name
}

// LocalPrefix is the key prefix of manual tasks (LOCAL-1). Tracker keys
// must never use it.
const LocalPrefix = "LOCAL"

// NextLocalKey returns LOCAL-<n> with n one above the highest existing LOCAL key.
func NextLocalKey(existing []string) string {
	maxN := 0
	for _, k := range existing {
		var n int
		if _, err := fmt.Sscanf(k, LocalPrefix+"-%d", &n); err == nil && n > maxN {
			maxN = n
		}
	}
	return fmt.Sprintf("%s-%d", LocalPrefix, maxN+1)
}

// ValidBranchName reports why name can't be used as a branch name. It is a
// pure, conservative subset of git's ref-name rules (git check-ref-format),
// so the adapter's check is a second line of defense, not the first.
func ValidBranchName(name string) error {
	bad := func(why string) error { return fmt.Errorf("invalid branch name %q: %s", name, why) }
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("a branch name is required")
	case name == "@" || name == "HEAD":
		return bad("reserved name")
	case strings.HasPrefix(name, "-"):
		return bad("can't start with '-'")
	case strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/"):
		return bad("can't start or end with '/'")
	case strings.HasSuffix(name, ".") || strings.HasSuffix(name, ".lock"):
		return bad("can't end with '.' or '.lock'")
	case strings.Contains(name, ".."):
		return bad("can't contain '..'")
	case strings.Contains(name, "//"):
		return bad("can't contain '//'")
	case strings.Contains(name, "@{"):
		return bad("can't contain '@{'")
	}
	for _, r := range name {
		switch {
		case unicode.IsSpace(r):
			return bad("can't contain spaces")
		case unicode.IsControl(r):
			return bad("can't contain control characters")
		case strings.ContainsRune("~^:?*[\\", r):
			return bad("can't contain any of ~ ^ : ? * [ \\")
		}
	}
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return bad("no path component may start with '.'")
		}
		if strings.HasSuffix(part, ".lock") {
			return bad("no path component may end with '.lock'")
		}
	}
	return nil
}
