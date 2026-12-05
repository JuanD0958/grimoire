// Package fsstore persists Grimoire state as YAML/Markdown on disk: atomic
// writes, path validation, schema validation, and the single-instance lock.
package fsstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrOutsideRoot is returned when a path would escape its allowed root.
var ErrOutsideRoot = errors.New("path escapes allowed root")

// SafeJoin joins elems onto root and guarantees the result stays inside root.
// Absolute elements, ".." traversal and symlinked parents that point outside
// root are rejected. root itself must be absolute.
func SafeJoin(root string, elems ...string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", fmt.Errorf("%w: root %q is not absolute", ErrOutsideRoot, root)
	}
	root = filepath.Clean(root)
	for _, e := range elems {
		if filepath.IsAbs(e) {
			return "", fmt.Errorf("%w: %q is absolute", ErrOutsideRoot, e)
		}
	}
	p := filepath.Join(append([]string{root}, elems...)...)
	if !within(p, root) {
		return "", fmt.Errorf("%w: %q", ErrOutsideRoot, p)
	}
	// Resolve symlinks on the deepest existing ancestor so a link inside root
	// can't redirect writes outside it.
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		if os.IsNotExist(err) {
			return p, nil
		}
		return "", err
	}
	existing := p
	for {
		if _, err := os.Lstat(existing); err == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		existing = parent
	}
	realExisting, err := filepath.EvalSymlinks(existing)
	if err != nil {
		return "", err
	}
	if !within(realExisting, realRoot) {
		return "", fmt.Errorf("%w: %q resolves outside root", ErrOutsideRoot, p)
	}
	return p, nil
}

func within(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// WriteFileAtomic writes data to path via a temp file in the same directory,
// fsync, and rename, so readers never see a partial file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		cleanup()
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
