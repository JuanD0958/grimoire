package fsstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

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

// SeedWorkflows copies built-in workflows (and _protocols) into
// ~/.grimoire/workflows. A folder that already exists is never touched
// (user edits win); updates are explicit (UpdateBuiltin).
func (h *Home) SeedWorkflows() error {
	ids, err := builtinIDs()
	if err != nil {
		return err
	}
	for _, id := range ids {
		dst, err := SafeJoin(h.WorkflowsDir(), id)
		if err != nil {
			return err
		}
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := h.seedOne(id); err != nil {
			return err
		}
	}
	return nil
}

// seedOne writes one embedded built-in folder and its manifest.
func (h *Home) seedOne(id string) error {
	dst, err := SafeJoin(h.WorkflowsDir(), id)
	if err != nil {
		return err
	}
	files, err := embeddedFiles(id)
	if err != nil {
		return err
	}
	for rel, data := range files {
		target, err := SafeJoin(dst, rel)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := WriteFileAtomic(target, data, 0o644); err != nil {
			return fmt.Errorf("seed workflow %s: %w", id, err)
		}
	}
	return writeManifest(dst, files)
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

// ProtocolsDir is the shared protocols folder inside a workflows root.
const ProtocolsDir = "_protocols"

// loadProtocols reads <root>/_protocols/*.md (none when missing).
func loadProtocols(root string) (map[string]string, error) {
	dir := filepath.Join(root, ProtocolsDir)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".md" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out[strings.TrimSuffix(e.Name(), ".md")] = string(b)
	}
	return out, nil
}

// ListGlobalWorkflows implements ports.WorkflowSource. The protected
// workflows are always listed, once, whatever the home folder holds: a home
// folder with a protected id is ignored.
func (h *Home) ListGlobalWorkflows() ([]string, error) {
	ids, err := listDirs(h.WorkflowsDir())
	if err != nil {
		return nil, err
	}
	ids = slices.DeleteFunc(ids, workflow.IsProtected)
	ids = append(ids, workflow.ProtectedIDs()...)
	sort.Strings(ids)
	return ids, nil
}

// loadProtected loads a protected workflow from the runtime copy written at
// start, with the protocols shipped next to it (never the editable global
// ones). Until SyncProtected has run, and when it could not write the copy, it
// returns an error rather than reading whatever an earlier start left behind.
func (h *Home) loadProtected(id string) (*workflow.Loaded, error) {
	if !h.protectedSynced {
		return nil, fmt.Errorf("protected workflow %s is unavailable: not synced yet (SyncProtected was not called)", id)
	}
	if h.protectedErr != nil {
		return nil, fmt.Errorf("protected workflow %s is unavailable: %w", id, h.protectedErr)
	}
	dir, err := SafeJoin(h.ProtectedDir(), id)
	if err != nil {
		return nil, err
	}
	l, err := loadWorkflowDir(dir, workflow.Protected)
	if err != nil {
		return nil, fmt.Errorf("protected workflow %s: %w", id, err)
	}
	if l.Def.Extends != "" || l.Def.ID != id {
		return nil, fmt.Errorf("protected workflow %s: invalid definition", id)
	}
	if l.ProtocolTexts, err = loadProtocols(h.ProtectedDir()); err != nil {
		return nil, err
	}
	return l, nil
}

// ShadowedProtected implements ports.WorkflowSource.
func (h *Home) ShadowedProtected(repo string) ([]ports.ShadowedWorkflow, error) {
	var out []ports.ShadowedWorkflow
	for _, id := range workflow.ProtectedIDs() {
		sw := ports.ShadowedWorkflow{ID: id}
		if _, err := os.Lstat(filepath.Join(h.WorkflowsDir(), id)); err == nil {
			sw.Home = true
		}
		if repo != "" {
			if _, err := os.Lstat(filepath.Join(localWorkflowsDir(repo), id)); err == nil {
				sw.Repo = true
			}
		}
		if sw.Home || sw.Repo {
			out = append(out, sw)
		}
	}
	return out, nil
}

// LoadGlobalWorkflow implements ports.WorkflowSource.
func (h *Home) LoadGlobalWorkflow(id string) (*workflow.Loaded, error) {
	if workflow.IsProtected(id) {
		return h.loadProtected(id)
	}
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
	if l.ProtocolTexts, err = loadProtocols(h.WorkflowsDir()); err != nil {
		return nil, err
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
	if workflow.IsProtected(id) {
		return nil, workflow.ProtectedError(id)
	}
	dir, err := SafeJoin(localWorkflowsDir(repo), id)
	if err != nil {
		return nil, err
	}
	l, err := loadWorkflowDir(dir, workflow.Local)
	if err != nil {
		return nil, err
	}
	if l.ProtocolTexts, err = loadProtocols(localWorkflowsDir(repo)); err != nil {
		return nil, err
	}
	return l, nil
}

// LocalWorkflowPath implements ports.WorkflowSource.
func (h *Home) LocalWorkflowPath(repo, id string) string {
	dir, err := SafeJoin(localWorkflowsDir(repo), id)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "workflow.yaml")
}

// ScaffoldOverride implements ports.WorkflowSource: it writes
// <repo>/.grimoire/workflows/<id>/workflow.yaml extending the global one.
// Global files are never modified.
func (h *Home) ScaffoldOverride(repo, id string) (string, error) {
	if workflow.IsProtected(id) {
		return "", workflow.ProtectedError(id)
	}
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
  # Example: run a stage on another model (an alias such as haiku, sonnet or opus)
  #   review:
  #     model: sonnet
  add_stages: []
  # - after: review
  #   dir: stages/security-review   # stage.yaml + instructions.md
  remove_stages: []
  # model: sonnet   # default model of the stages that name none
`, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return p, WriteFileAtomic(p, []byte(content), 0o644)
}
