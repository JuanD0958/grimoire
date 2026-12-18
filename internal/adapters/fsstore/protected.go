package fsstore

import (
	"bytes"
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
// protected workflows (<id>/ and _protocols/), synced at every start.
func (h *Home) ProtectedDir() string { return filepath.Join(h.Root, "runtime", "protected") }

// SyncProtected brings ProtectedDir in line with the embedded protected
// content and records why it could not (see loadProtected). It must run while
// the single-instance lock is held: Init does not call it, so a second launch
// that the lock is about to refuse cannot replace the folder a running
// instance is reading. The error is also returned so the caller can log it;
// it must not stop start (spec R2.S6). Call it once at start, before the Home
// is shared with other goroutines: it is not safe for concurrent use.
func (h *Home) SyncProtected() error {
	h.protectedErr = h.syncProtected()
	h.protectedSynced = true
	return h.protectedErr
}

// syncProtected replaces ProtectedDir with the embedded protected content,
// so edits, deletions and extra files in the copy are undone at every start.
// A copy that already matches is left alone (no file is touched). Otherwise
// the copy is built in a scratch folder and renamed into place: a reader sees
// the old copy or the new one, never a half-written one. The destination is
// replaced even when it is a symlink (the link is removed, never followed).
func (h *Home) syncProtected() (err error) {
	rt := filepath.Join(h.Root, "runtime")
	if err := os.MkdirAll(rt, 0o700); err != nil {
		return err
	}
	h.removeProtectedScratch(rt)
	if h.protectedCurrent() {
		return nil
	}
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

// protectedCurrent reports whether ProtectedDir is a real folder holding
// exactly the embedded protected files and folders, byte for byte. Anything
// else (a symlink, an extra or missing entry, different bytes) is not current.
func (h *Home) protectedCurrent() bool {
	dst := h.ProtectedDir()
	if fi, err := os.Lstat(dst); err != nil || !fi.IsDir() {
		return false // missing, or a symlink or file in the way
	}
	wantFiles, wantDirs := map[string][]byte{}, map[string]bool{}
	err := fs.WalkDir(assets.Protected, protectedRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, protectedRoot), "/")
		switch {
		case rel == "":
		case d.IsDir():
			wantDirs[rel] = true
		default:
			b, err := assets.Protected.ReadFile(p)
			wantFiles[rel] = b
			return err
		}
		return nil
	})
	if err != nil {
		return false
	}
	files, dirs := 0, 0
	err = filepath.WalkDir(dst, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dst, p)
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			dirs++
			if !wantDirs[rel] {
				return fs.ErrInvalid
			}
			return nil
		}
		want, ok := wantFiles[rel]
		if !ok || !d.Type().IsRegular() { // also rejects symlinks and other types
			return fs.ErrInvalid
		}
		got, err := os.ReadFile(p)
		if err != nil || !bytes.Equal(got, want) {
			return fs.ErrInvalid
		}
		files++
		return nil
	})
	return err == nil && files == len(wantFiles) && dirs == len(wantDirs)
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
		// The scratch folder is renamed into place as a whole, so a plain
		// write is enough (a crash leaves a scratch folder that is removed).
		return os.WriteFile(target, b, 0o644)
	})
}
