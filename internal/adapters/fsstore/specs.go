package fsstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// SpecsDirName is the private living-specs folder inside <repo>/.grimoire.
const SpecsDirName = "specs"

// SpecsAccess creates <repo>/.grimoire/specs/ if missing and resolves the
// optional external spec folder (project.yaml specs.external_dir) inside the
// task worktree. An invalid external folder is not an error: it is dropped and
// explained in Notice. Only the private folder is ever created.
func (h *Home) SpecsAccess(repo, worktree string) (ports.SpecsAccess, error) {
	dir, err := SafeJoin(projectRoot(repo), SpecsDirName)
	if err != nil {
		return ports.SpecsAccess{}, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ports.SpecsAccess{}, err
	}
	acc := ports.SpecsAccess{Dir: dir}
	p, err := h.LoadProject(repo)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			// A broken project.yaml must not hide the setting silently.
			acc.Notice = fmt.Sprintf("project.yaml could not be read, so specs.external_dir is ignored: %v", err)
		}
		return acc, nil
	}
	if p.Specs.ExternalDir == "" {
		return acc, nil // no external folder: private only
	}
	ext := p.Specs.ExternalDir
	if err := environment.ValidateExternalSpecsDir(ext); err != nil {
		acc.Notice = fmt.Sprintf("specs.external_dir %q ignored: %v", ext, err)
		return acc, nil
	}
	if worktree == "" {
		acc.Notice = fmt.Sprintf("specs.external_dir %q ignored: no worktree", ext)
		return acc, nil
	}
	abs, err := SafeJoin(worktree, filepath.FromSlash(ext))
	if err != nil {
		acc.Notice = fmt.Sprintf("specs.external_dir %q ignored: %v", ext, err)
		return acc, nil
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		acc.Notice = fmt.Sprintf("specs.external_dir %q ignored: not a folder in the worktree", ext)
		return acc, nil
	}
	acc.ExternalDir = abs
	return acc, nil
}
