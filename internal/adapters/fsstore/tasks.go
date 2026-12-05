package fsstore

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Schema names for task data.
const (
	SchemaTask    = "task"
	SchemaSession = "session"
)

var (
	_ ports.TaskStore    = (*Home)(nil)
	_ ports.SessionStore = (*Home)(nil)
)

// TaskDir implements ports.TaskStore: <repo>/.grimoire/tasks/<KEY>.
func (h *Home) TaskDir(repo, key string) (string, error) {
	if !task.ValidKey(key) {
		return "", task.ErrInvalidKey{Key: key}
	}
	return SafeJoin(projectRoot(repo), "tasks", key)
}

// ListTasks implements ports.TaskStore. Folders without a valid task.yaml are skipped.
func (h *Home) ListTasks(repo string) ([]task.Task, error) {
	dir, err := SafeJoin(projectRoot(repo), "tasks")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []task.Task
	for _, e := range entries {
		if !e.IsDir() || !task.ValidKey(e.Name()) {
			continue
		}
		t, err := h.GetTask(repo, e.Name())
		if err != nil {
			continue
		}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}

// GetTask implements ports.TaskStore.
func (h *Home) GetTask(repo, key string) (task.Task, error) {
	var t task.Task
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return t, err
	}
	return t, ReadYAML(filepath.Join(dir, "task.yaml"), SchemaTask, &t)
}

// CreateTask implements ports.TaskStore. It fails if the task already exists.
func (h *Home) CreateTask(repo string, t task.Task) error {
	dir, err := h.TaskDir(repo, t.Key)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "task.yaml")); err == nil {
		return fmt.Errorf("task %s already exists", t.Key)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sessions"), 0o755); err != nil {
		return err
	}
	return WriteYAML(filepath.Join(dir, "task.yaml"), SchemaTask, t, 0o644)
}

// SaveTask implements ports.TaskStore.
func (h *Home) SaveTask(repo string, t task.Task) error {
	dir, err := h.TaskDir(repo, t.Key)
	if err != nil {
		return err
	}
	return WriteYAML(filepath.Join(dir, "task.yaml"), SchemaTask, t, 0o644)
}

// CopyIntoWorktree implements ports.TaskStore (Q-06 opt-in copy list).
// Existing destination files are never overwritten.
func (h *Home) CopyIntoWorktree(repo, worktree string, files []string) ([]string, error) {
	var copied []string
	for _, f := range files {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		src, err := SafeJoin(repo, f)
		if err != nil {
			return copied, err
		}
		dst, err := SafeJoin(worktree, f)
		if err != nil {
			return copied, err
		}
		st, err := os.Stat(src)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && st.IsDir()) {
			continue
		}
		if err != nil {
			return copied, err
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := copyFile(src, dst, st.Mode().Perm()); err != nil {
			return copied, err
		}
		copied = append(copied, f)
	}
	return copied, nil
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (h *Home) sessionPath(repo, key, id string) (string, error) {
	if !session.ValidID(id) {
		return "", fmt.Errorf("invalid session id %q", id)
	}
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return "", err
	}
	return SafeJoin(dir, "sessions", id+".yaml")
}

// SaveSession implements ports.SessionStore.
func (h *Home) SaveSession(repo string, s session.Session) error {
	p, err := h.sessionPath(repo, s.Task, s.ID)
	if err != nil {
		return err
	}
	if s.Version == 0 {
		s.Version = session.Version
	}
	return WriteYAML(p, SchemaSession, s, 0o644)
}

// ListSessions implements ports.SessionStore, newest first.
func (h *Home) ListSessions(repo, key string) ([]session.Session, error) {
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "sessions"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []session.Session
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".yaml")
		if !ok || !session.ValidID(id) {
			continue
		}
		var s session.Session
		if err := ReadYAML(filepath.Join(dir, "sessions", e.Name()), SchemaSession, &s); err == nil {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out, nil
}
