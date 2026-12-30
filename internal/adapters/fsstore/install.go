package fsstore

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Commit steps, as passed to the fault seam.
const (
	stepStage   = "stage"
	stepHistory = "history"
	stepSwap    = "swap"
	stepIndex   = "index"
	// stepRollback is called while undoing a swap, after the staged folder
	// was removed (a test seam; its error is ignored).
	stepRollback = "rollback"
)

// customMarkerBody is the content of a freshly written custom marker.
const customMarkerBody = "{\"custom\": true}\n"

func (h *Home) fault(step string) error {
	if h.faultAt == nil {
		return nil
	}
	return h.faultAt(step)
}

// Commit implements ports.WorkflowInstaller. Order: stage the new folder,
// copy the installed one into history, swap by rename, write the index; any
// failure undoes what was done, so the installed folder, the history and the
// index are exactly as before. Pruning runs last and only warns.
func (h *Home) Commit(c ports.InstallCommit) (warnings []string, err error) {
	if err := checkID(c.ID); err != nil {
		return nil, err
	}
	root := h.WorkflowsDir()
	target, err := SafeJoin(root, c.ID)
	if err != nil {
		return nil, err
	}
	if v, _ := workflowMeta(c.Files); v != c.Version || c.Version == "" {
		return nil, fmt.Errorf("stamped workflow_version is %q, expected %q (workflow.yaml must be a block-style YAML mapping)", v, c.Version)
	}
	indexData, err := encodeIndex(c.Index)
	if err != nil {
		return nil, err
	}
	indexPath, err := h.historyPath(c.ID, HistoryIndex)
	if err != nil {
		return nil, err
	}
	var prevDest string
	if c.PreviousDir != "" {
		if prevDest, err = h.historyPath(c.ID, c.PreviousDir); err != nil {
			return nil, err
		}
		if _, err := os.Lstat(prevDest); err == nil {
			return nil, fmt.Errorf("history already has a folder %s for %s (%s): it is not in the index, so restore from it or remove it, then install again", c.PreviousDir, c.ID, prevDest)
		}
	}
	stagingRoot, err := SafeJoin(root, StagingDir)
	if err != nil {
		return nil, err
	}
	// Staging is only used by this call (one install at a time), so anything
	// left there is debris from an interrupted install.
	if err := os.RemoveAll(stagingRoot); err != nil {
		return nil, fmt.Errorf("clear staging: %w", err)
	}
	if err := os.MkdirAll(stagingRoot, 0o755); err != nil {
		return nil, err
	}
	work, err := os.MkdirTemp(stagingRoot, c.ID+"-")
	if err != nil {
		return nil, err
	}
	keepWork := false // set when work/old is the only copy of the previous version
	defer func() {
		if !keepWork {
			_ = os.RemoveAll(work)
		}
		_ = os.Remove(stagingRoot) // only when empty
	}()

	// 1. Stage the new folder, marker included.
	if err := h.fault(stepStage); err != nil {
		return nil, err
	}
	newDir := filepath.Join(work, "new")
	if err := writeSnapshot(newDir, c.Files); err != nil {
		return nil, fmt.Errorf("stage new version: %w", err)
	}
	if err := WriteFileAtomic(filepath.Join(newDir, CustomMarker), []byte(customMarkerBody), 0o644); err != nil {
		return nil, fmt.Errorf("stage marker: %w", err)
	}

	// 2. Copy the installed folder (without the marker) next to it, then
	// move the copy into history.
	fi, statErr := os.Lstat(target)
	hadInstalled := statErr == nil
	if hadInstalled && (!fi.IsDir() || fi.Mode()&os.ModeSymlink != 0) {
		return nil, fmt.Errorf("%s is not a plain folder; refusing to replace it", target)
	}
	if hadInstalled != (c.PreviousDir != "") {
		return nil, fmt.Errorf("install of %s: installed folder and previous version disagree", c.ID)
	}
	histCreated := false
	backupDest := ""
	if hadInstalled {
		if err := h.fault(stepHistory); err != nil {
			return nil, err
		}
		prevCopy := filepath.Join(work, "prev")
		if err := copyFolder(target, prevCopy, CustomMarker); err != nil {
			return nil, fmt.Errorf("copy previous version: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(prevDest), 0o755); err != nil {
			return nil, err
		}
		if err := os.Rename(prevCopy, prevDest); err != nil {
			return nil, fmt.Errorf("move previous version into history: %w", err)
		}
		histCreated = true
	}
	undoHistory := func() {
		if backupDest != "" {
			_ = os.RemoveAll(backupDest)
			_ = os.Remove(filepath.Dir(backupDest)) // only when empty
		}
		if histCreated {
			_ = os.RemoveAll(prevDest)
		}
		h.removeEmptyHistory(c.ID)
	}

	if c.FromBuiltin {
		// A seeded built-in becomes a custom copy: the whole old folder is
		// kept in .backup/ (like UpdateBuiltin does) before anything is
		// replaced, and its manifest stays out of the history.
		if !hadInstalled {
			return nil, fmt.Errorf("%s is not installed, so there is no built-in to copy", c.ID)
		}
		if _, err := os.Stat(filepath.Join(target, BuiltinManifest)); err != nil {
			undoHistory()
			return nil, fmt.Errorf("%s is not a seeded built-in folder", c.ID)
		}
		var berr error
		if backupDest, berr = SafeJoin(root, ".backup", c.ID+"-"+time.Now().Format("20060102-150405")); berr == nil {
			if berr = os.MkdirAll(filepath.Dir(backupDest), 0o755); berr == nil {
				berr = copyFolder(target, backupDest, "")
			}
		}
		if berr == nil {
			if berr = os.Remove(filepath.Join(prevDest, BuiltinManifest)); berr != nil {
				berr = fmt.Errorf("prepare the history copy: %w", berr)
			}
		}
		if berr != nil {
			undoHistory()
			return nil, fmt.Errorf("back up the built-in folder: %w", berr)
		}
	}

	// 3. Swap: the installed folder moves aside, the staged one takes its
	// place. The old folder stays in work/ until the install is done.
	if err := h.fault(stepSwap); err != nil {
		undoHistory()
		return nil, err
	}
	oldDir := filepath.Join(work, "old")
	if hadInstalled {
		if err := os.Rename(target, oldDir); err != nil {
			undoHistory()
			return nil, fmt.Errorf("move installed folder aside: %w", err)
		}
	}
	placed := false // the staged folder is at target; only then is target ours to remove
	// fail undoes the swap and returns err. If the previous version cannot be
	// put back, nothing else is deleted: work/old and the history copy stay,
	// and the error says where.
	fail := func(err error) error {
		if placed {
			_ = os.RemoveAll(target)
		}
		_ = h.fault(stepRollback)
		if hadInstalled {
			if rerr := os.Rename(oldDir, target); rerr != nil {
				keepWork = true
				return fmt.Errorf("%w; rollback failed and %s could not be restored: the previous version is kept in %s "+
					"(copy it back to %s or remove it before installing again; %s is temporary): %w",
					err, target, prevDest, target, oldDir, rerr)
			}
		}
		undoHistory()
		return err
	}
	if err := os.Rename(newDir, target); err != nil {
		return nil, fail(fmt.Errorf("move new version into place: %w", err))
	}
	placed = true

	// 4. The index goes last; it is one atomic file write.
	if err := h.fault(stepIndex); err != nil {
		return nil, fail(err)
	}
	if err := os.MkdirAll(filepath.Dir(indexPath), 0o755); err != nil {
		return nil, fail(err)
	}
	if err := WriteFileAtomic(indexPath, indexData, 0o644); err != nil {
		return nil, fail(fmt.Errorf("write history index: %w", err))
	}

	// Committed. Pruning must not undo it.
	for _, name := range c.Prune {
		p, err := h.historyPath(c.ID, name)
		if err == nil {
			err = os.RemoveAll(p)
		}
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("could not remove the pruned version %s: %v", name, err))
		}
	}
	return warnings, nil
}

// removeEmptyHistory removes .history/<id>/ and .history/ when a rolled-back
// install left them empty (os.Remove refuses non-empty folders).
func (h *Home) removeEmptyHistory(id string) {
	if p, err := h.historyPath(id); err == nil {
		_ = os.Remove(p)
	}
	if p, err := SafeJoin(h.WorkflowsDir(), HistoryDir); err == nil {
		_ = os.Remove(p)
	}
}

// writeSnapshot writes s under dir, every path confined with SafeJoin.
func writeSnapshot(dir string, s workflow.Snapshot) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range s.Files {
		p, err := SafeJoin(dir, strings.Split(f.Path, "/")...)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := WriteFileAtomic(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// copyFolder copies the regular files and folders of src to dst, skipping a
// top-level file named skip and anything that is not a regular file or
// folder.
func copyFolder(src, dst, skip string) error {
	return copyFolderAt(src, dst, "", skip)
}

func copyFolderAt(src, dst, rel, skip string) error {
	if err := os.MkdirAll(filepath.Join(dst, rel), 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(src, rel))
	if err != nil {
		return err
	}
	for _, e := range entries {
		er := path.Join(rel, e.Name())
		if rel == "" && e.Name() == skip {
			continue
		}
		switch {
		case e.IsDir():
			if err := copyFolderAt(src, dst, er, skip); err != nil {
				return err
			}
		case e.Type().IsRegular():
			b, err := os.ReadFile(filepath.Join(src, er))
			if err != nil {
				return err
			}
			if err := WriteFileAtomic(filepath.Join(dst, er), b, 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}
