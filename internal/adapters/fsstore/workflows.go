package fsstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Schema names for workflow files.
const (
	SchemaWorkflow = "workflow"
	SchemaStage    = "stage"
)

var _ ports.WorkflowSource = (*Home)(nil)

// WorkflowsDir is ~/.grimoire/workflows.
func (h *Home) WorkflowsDir() string { return filepath.Join(h.Root, "workflows") }

// SeedWorkflows copies built-in workflows into ~/.grimoire/workflows. A
// workflow directory that already exists is never touched (user edits win).
func (h *Home) SeedWorkflows() error {
	entries, err := fs.ReadDir(assets.Workflows, "workflows")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dst, err := SafeJoin(h.WorkflowsDir(), e.Name())
		if err != nil {
			return err
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		src := path.Join("workflows", e.Name())
		err = fs.WalkDir(assets.Workflows, src, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(src, p)
			target, err := SafeJoin(dst, rel)
			if err != nil {
				return err
			}
			if d.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			data, err := assets.Workflows.ReadFile(p)
			if err != nil {
				return err
			}
			return WriteFileAtomic(target, data, 0o644)
		})
		if err != nil {
			return fmt.Errorf("seed workflow %s: %w", e.Name(), err)
		}
	}
	return nil
}

// loadDef reads and validates <dir>/workflow.yaml.
func loadDef(dir string) (workflow.Def, error) {
	var d workflow.Def
	err := ReadYAML(filepath.Join(dir, "workflow.yaml"), SchemaWorkflow, &d)
	return d, err
}

// loadStage reads <dir>/stage.yaml, instructions.md and template.md.
func loadStage(dir string) (workflow.Stage, error) {
	var s workflow.Stage
	if err := ReadYAML(filepath.Join(dir, "stage.yaml"), SchemaStage, &s); err != nil {
		return s, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "instructions.md")); err == nil {
		s.Instructions = string(b)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return s, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "template.md")); err == nil {
		s.Template = string(b)
	}
	return s, nil
}

func loadWorkflowDir(dir string, src workflow.Source) (*workflow.Loaded, error) {
	d, err := loadDef(dir)
	if err != nil {
		return nil, err
	}
	l := &workflow.Loaded{Def: d, Source: src, Dir: dir}
	if d.Extends == "" {
		for _, id := range d.Stages {
			sd, err := SafeJoin(dir, "stages", id)
			if err != nil {
				return nil, err
			}
			s, err := loadStage(sd)
			if err != nil {
				return nil, fmt.Errorf("stage %s: %w", id, err)
			}
			if s.ID != id {
				return nil, fmt.Errorf("%s: stage.yaml id %q doesn't match directory", sd, s.ID)
			}
			l.Stages = append(l.Stages, s)
		}
		return l, nil
	}
	// An override: load referenced instruction files and added stage dirs,
	// confined to the local workflow directory.
	if o := d.Overrides; o != nil {
		for id, ov := range o.Stages {
			if ov.Instructions != nil {
				p, err := SafeJoin(dir, ov.Instructions.File)
				if err != nil {
					return nil, err
				}
				b, err := os.ReadFile(p)
				if err != nil {
					return nil, fmt.Errorf("stage %s instructions: %w", id, err)
				}
				ov.Instructions.Text = string(b)
				o.Stages[id] = ov
			}
		}
		for i, a := range o.AddStages {
			p, err := SafeJoin(dir, a.Dir)
			if err != nil {
				return nil, err
			}
			s, err := loadStage(p)
			if err != nil {
				return nil, fmt.Errorf("add_stages %s: %w", a.Dir, err)
			}
			o.AddStages[i].Stage = s
		}
	}
	return l, nil
}

func listDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(root, e.Name(), "workflow.yaml")); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// ListGlobalWorkflows implements ports.WorkflowSource.
func (h *Home) ListGlobalWorkflows() ([]string, error) { return listDirs(h.WorkflowsDir()) }

// LoadGlobalWorkflow implements ports.WorkflowSource.
func (h *Home) LoadGlobalWorkflow(id string) (*workflow.Loaded, error) {
	dir, err := SafeJoin(h.WorkflowsDir(), id)
	if err != nil {
		return nil, err
	}
	l, err := loadWorkflowDir(dir, workflow.Global)
	if err != nil {
		return nil, err
	}
	if l.Def.Extends != "" {
		return nil, fmt.Errorf("global workflow %s can't extend another workflow", id)
	}
	return l, nil
}

func localWorkflowsDir(repo string) string { return filepath.Join(projectRoot(repo), "workflows") }

// ListLocalWorkflows implements ports.WorkflowSource.
func (h *Home) ListLocalWorkflows(repo string) ([]string, error) {
	return listDirs(localWorkflowsDir(repo))
}

// LoadLocalWorkflow implements ports.WorkflowSource.
func (h *Home) LoadLocalWorkflow(repo, id string) (*workflow.Loaded, error) {
	dir, err := SafeJoin(localWorkflowsDir(repo), id)
	if err != nil {
		return nil, err
	}
	return loadWorkflowDir(dir, workflow.Local)
}

// ScaffoldOverride implements ports.WorkflowSource: it writes
// <repo>/.grimoire/workflows/<id>/workflow.yaml extending the global one.
// Global files are never modified.
func (h *Home) ScaffoldOverride(repo, id string) (string, error) {
	dir, err := SafeJoin(localWorkflowsDir(repo), id)
	if err != nil {
		return "", err
	}
	p := filepath.Join(dir, "workflow.yaml")
	if _, err := os.Stat(p); err == nil {
		return p, fmt.Errorf("%s already exists", p)
	}
	content := fmt.Sprintf(`# Repository override of the global %[1]q workflow.
# Global files under ~/.grimoire/workflows are never modified by overrides.
version: 1
id: %[1]s
extends: global:%[1]s
overrides:
  stages: {}
  # Example: append repo-specific instructions to a stage
  #   implementation:
  #     instructions: { mode: append, file: stages/implementation/extra.md }
  # Example: require approval after review
  #   review:
  #     approval: after
  add_stages: []
  # - after: review
  #   dir: stages/security-review   # stage.yaml + instructions.md
  remove_stages: []
`, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return p, WriteFileAtomic(p, []byte(content), 0o644)
}
