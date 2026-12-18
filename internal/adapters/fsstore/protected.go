package fsstore

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/JuanD0958/grimoire/assets"
)

// protectedRoot is the embed root of the protected workflows.
const protectedRoot = "protected"

// protectedTmpPrefix names the scratch folders of syncProtected (a crashed
// start may leave one behind; the next start removes them).
const protectedTmpPrefix = ".protected-"

// ProtectedDir is ~/.grimoire/runtime/protected: the runtime copy of the
// protected workflows (<id>/ and _protocols/), rewritten at every start.
func (h *Home) ProtectedDir() string { return filepath.Join(h.Root, "runtime", "protected") }

// syncProtected replaces ProtectedDir with the embedded protected content,
// so edits, deletions and extra files in the copy are undone at every start.
// The copy is built in a scratch folder and renamed into place: a reader sees
// the old copy or the new one, never a half-written one. The destination is
// replaced even when it is a symlink (the link is removed, never followed).
func (h *Home) syncProtected() (err error) {
	rt := filepath.Join(h.Root, "runtime")
	if err := os.MkdirAll(rt, 0o700); err != nil {
		return err
	}
	h.removeProtectedScratch(rt)
	tmp, err := os.MkdirTemp(rt, protectedTmpPrefix+"new-")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(tmp)
		}
	}()
	if err = writeProtectedTree(tmp); err != nil {
		return err
	}
	dst := h.ProtectedDir()
	old := ""
	if _, lerr := os.Lstat(dst); lerr == nil {
		old = filepath.Join(rt, protectedTmpPrefix+"old-"+filepath.Base(tmp))
		if err = os.Rename(dst, old); err != nil {
			return fmt.Errorf("replace %s: %w", dst, err)
		}
	}
	if err = os.Rename(tmp, dst); err != nil {
		if old != "" {
			_ = os.Rename(old, dst) // put the previous copy back
		}
		return fmt.Errorf("replace %s: %w", dst, err)
	}
	if old != "" {
		_ = os.RemoveAll(old) // removes a symlink without following it
	}
	return nil
}

// removeProtectedScratch deletes scratch folders left by an interrupted start.
func (h *Home) removeProtectedScratch(rt string) {
	entries, err := os.ReadDir(rt)
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), protectedTmpPrefix) {
			_ = os.RemoveAll(filepath.Join(rt, e.Name()))
		}
	}
}

// writeProtectedTree writes every embedded protected file under dst.
func writeProtectedTree(dst string) error {
	return fs.WalkDir(assets.Protected, protectedRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, protectedRoot), "/")
		if rel == "" {
			return nil
		}
		target, err := SafeJoin(dst, filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := assets.Protected.ReadFile(p)
		if err != nil {
			return err
		}
		return WriteFileAtomic(target, b, 0o644)
	})
}
