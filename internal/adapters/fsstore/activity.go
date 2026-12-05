package fsstore

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/JuanD0958/grimoire/internal/domain/task"
)

// ActivityFile is the per-task log of Grimoire actions.
const ActivityFile = "activity.jsonl"

var activityMu sync.Mutex

// ListArtifacts implements ports.TaskStore: regular files in the task
// folder (not sessions/), sorted.
func (h *Home) ListArtifacts(repo, key string) ([]string, error) {
	dir, err := h.TaskDir(repo, key)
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
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// AppendActivity implements ports.TaskStore.
func (h *Home) AppendActivity(repo, key string, e task.ActivityEntry) error {
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return err
	}
	p, err := SafeJoin(dir, ActivityFile)
	if err != nil {
		return err
	}
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	activityMu.Lock()
	defer activityMu.Unlock()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// ReadActivity implements ports.TaskStore. Malformed lines are skipped.
func (h *Home) ReadActivity(repo, key string) ([]task.ActivityEntry, error) {
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return nil, err
	}
	p, err := SafeJoin(dir, ActivityFile)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []task.ActivityEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		var e task.ActivityEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && e.Kind != "" {
			out = append(out, e)
		}
	}
	return out, sc.Err()
}

// MemoryFiles returns the absolute paths of <repo>/.grimoire/memory/*.md
// (sorted; none when the folder is missing).
func (h *Home) MemoryFiles(repo string) ([]string, error) {
	dir, err := SafeJoin(projectRoot(repo), "memory")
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
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && filepath.Ext(e.Name()) == ".md" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}
