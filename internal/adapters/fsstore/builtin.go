package fsstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"time"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// BuiltinManifest records the files seeded into a built-in folder.
const BuiltinManifest = ".builtin.json"

type manifest struct {
	Files map[string]string `json:"files"` // rel → sha256
}

type previousFile struct {
	Workflows map[string]map[string][]string `json:"workflows"`
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// embeddedFiles returns rel → content for an embedded built-in folder.
func embeddedFiles(id string) (map[string][]byte, error) {
	out := map[string][]byte{}
	root := path.Join("workflows", id)
	err := fs.WalkDir(assets.Workflows, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := assets.Workflows.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = b
		return nil
	})
	return out, err
}

// userFiles returns rel → sha256 for a seeded folder (manifest excluded).
func userFiles(dir string) (map[string]string, error) {
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == BuiltinManifest || rel == CustomMarker {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = sha(b)
		return nil
	})
	return out, err
}

func writeManifest(dir string, files map[string][]byte) error {
	m := manifest{Files: map[string]string{}}
	for rel, b := range files {
		m.Files[rel] = sha(b)
	}
	b, _ := json.MarshalIndent(m, "", " ")
	return WriteFileAtomic(filepath.Join(dir, BuiltinManifest), b, 0o644)
}

func builtinIDs() ([]string, error) {
	entries, err := fs.ReadDir(assets.Workflows, "workflows")
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

// BuiltinStatus implements ports.WorkflowSource.
func (h *Home) BuiltinStatus() ([]ports.BuiltinStatus, error) {
	ids, err := builtinIDs()
	if err != nil {
		return nil, err
	}
	var prev previousFile
	_ = json.Unmarshal(assets.PreviousWorkflows, &prev)
	var out []ports.BuiltinStatus
	for _, id := range ids {
		dir := filepath.Join(h.WorkflowsDir(), id)
		if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
			continue // seeded at the next start
		}
		if isCustom(dir) {
			continue // the developer's own workflow: never reported, never replaced
		}
		emb, err := embeddedFiles(id)
		if err != nil {
			return nil, err
		}
		have, err := userFiles(dir)
		if err != nil {
			return nil, err
		}
		known := map[string][]string{}
		for rel, hs := range prev.Workflows[id] {
			known[rel] = append(known[rel], hs...)
		}
		if b, err := os.ReadFile(filepath.Join(dir, BuiltinManifest)); err == nil {
			var m manifest
			if json.Unmarshal(b, &m) == nil {
				for rel, hs := range m.Files {
					known[rel] = append(known[rel], hs)
				}
			}
		}
		st := ports.BuiltinStatus{ID: id, State: ports.BuiltinCurrent}
		modified := false
		for rel, h := range have {
			if e, ok := emb[rel]; !ok || sha(e) != h {
				st.Changed = append(st.Changed, rel)
			}
			current := emb[rel] != nil && sha(emb[rel]) == h
			if !current && !slices.Contains(known[rel], h) {
				modified = true
			}
		}
		for rel := range emb {
			if _, ok := have[rel]; !ok {
				st.Changed = append(st.Changed, rel)
			}
		}
		sort.Strings(st.Changed)
		switch {
		case len(st.Changed) == 0:
		case modified:
			st.State = ports.BuiltinModified
		default:
			st.State = ports.BuiltinOutdated
		}
		out = append(out, st)
	}
	return out, nil
}

// UpdateBuiltin implements ports.WorkflowSource.
func (h *Home) UpdateBuiltin(id string) (string, error) {
	if workflow.IsProtected(id) {
		return "", workflow.ProtectedError(id)
	}
	ids, err := builtinIDs()
	if err != nil {
		return "", err
	}
	if !slices.Contains(ids, id) {
		return "", fmt.Errorf("%s is not a built-in workflow", id)
	}
	dir, err := SafeJoin(h.WorkflowsDir(), id)
	if err != nil {
		return "", err
	}
	if isCustom(dir) {
		return "", fmt.Errorf("%s is a custom workflow and is never replaced by built-in updates", id)
	}
	backup := ""
	if _, err := os.Stat(dir); err == nil {
		b, err := SafeJoin(h.WorkflowsDir(), ".backup", id+"-"+time.Now().Format("20060102-150405"))
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(b), 0o755); err != nil {
			return "", err
		}
		if err := os.Rename(dir, b); err != nil {
			return "", err
		}
		backup = b
	}
	if err := h.seedOne(id); err != nil {
		return backup, err
	}
	return backup, nil
}
