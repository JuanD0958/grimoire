package fsstore

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

var _ ports.WorkflowInstaller = (*Home)(nil)

// BuiltinIDs implements ports.WorkflowInstaller.
func (h *Home) BuiltinIDs() ([]string, error) { return builtinIDs() }

// LintSnapshot implements ports.WorkflowInstaller. The linter reads a
// folder, so the snapshot is written to a throwaway folder under .staging
// and linted there; the folder is always removed.
func (h *Home) LintSnapshot(s workflow.Snapshot) ([]workflow.Finding, error) {
	stagingRoot, err := SafeJoin(h.WorkflowsDir(), StagingDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(stagingRoot, "lint-")
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = os.RemoveAll(work)
		_ = os.Remove(stagingRoot) // only when empty
	}()
	dir := filepath.Join(work, "draft")
	if err := writeSnapshot(dir, s); err != nil {
		return nil, err
	}
	in, err := LintLoad(dir, h.Root)
	if err != nil {
		return nil, err
	}
	return workflow.Lint(in), nil
}

// Installed implements ports.WorkflowInstaller.
func (h *Home) Installed(id string) (ports.InstalledWorkflow, error) {
	var out ports.InstalledWorkflow
	if err := checkID(id); err != nil {
		return out, err
	}
	dir, err := SafeJoin(h.WorkflowsDir(), id)
	if err != nil {
		return out, err
	}
	fi, err := os.Lstat(dir)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.Exists = true
	if !fi.IsDir() {
		return out, nil // a file or symlink under the id: not a custom workflow
	}
	out.Custom = isCustom(dir)
	if out.Snapshot, err = readFolder(dir, CustomMarker); err != nil {
		return out, err
	}
	// The built-in manifest belongs to the seeding, not to the workflow: it
	// is not part of what is audited, hashed or kept in the history.
	if i := slices.IndexFunc(out.Snapshot.Files, func(f workflow.File) bool { return f.Path == BuiltinManifest }); i >= 0 {
		out.Builtin = !out.Custom
		files := slices.Delete(slices.Clone(out.Snapshot.Files), i, i+1)
		out.Snapshot = workflow.NewSnapshot(files)
	}
	out.Version, out.Stages = workflowMeta(out.Snapshot)
	out.Index, out.HasIndex, err = h.readIndex(id)
	return out, err
}

// HistoryVersion implements ports.WorkflowInstaller.
func (h *Home) HistoryVersion(id, dirName string) (workflow.Snapshot, error) {
	if !workflow.ValidHistoryDir(dirName) {
		return workflow.Snapshot{}, fmt.Errorf("invalid history version %q", dirName)
	}
	dir, err := h.historyPath(id, dirName)
	if err != nil {
		return workflow.Snapshot{}, err
	}
	return readFolder(dir, "")
}

// workflowMeta reads workflow_version and the stage ids from a snapshot's
// workflow.yaml; anything unreadable is empty.
func workflowMeta(s workflow.Snapshot) (version string, stages []string) {
	data, ok := s.File(workflow.WorkflowFile)
	if !ok {
		return "", nil
	}
	var m struct {
		Version any      `yaml:"workflow_version"`
		Stages  []string `yaml:"stages"`
	}
	if yaml.Unmarshal(data, &m) != nil {
		return "", nil
	}
	if m.Version != nil {
		version = fmt.Sprint(m.Version)
	}
	return version, m.Stages
}

// readFolder reads every regular file under dir (symlinks and other types
// are skipped) into a snapshot, leaving out the top-level file skip.
func readFolder(dir, skip string) (workflow.Snapshot, error) {
	var files []workflow.File
	var walk func(rel string) error
	walk = func(rel string) error {
		entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return err
		}
		for _, e := range entries {
			er := path.Join(rel, e.Name())
			switch {
			case rel == "" && skip != "" && e.Name() == skip:
			case e.IsDir():
				if err := walk(er); err != nil {
					return err
				}
			case e.Type().IsRegular():
				b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(er)))
				if err != nil {
					return err
				}
				files = append(files, workflow.File{Path: strings.TrimPrefix(er, "/"), Data: b})
			}
		}
		return nil
	}
	if err := walk(""); err != nil {
		return workflow.Snapshot{}, err
	}
	return workflow.NewSnapshot(files), nil
}
