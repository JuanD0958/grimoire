package git

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// errOutside means a path resolves outside the worktree.
var errOutside = errors.New("path is outside the worktree")

// resolveInside joins rel to root and returns the path to read. Every
// directory on the way is resolved, and must stay inside root; the last
// element is not followed, so a symlink is never read through.
func resolveInside(root, rel string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if rel == "" || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s", errOutside, rel)
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Join(root, filepath.Dir(clean)))
	if err != nil {
		return "", err
	}
	if dir != realRoot && !strings.HasPrefix(dir, realRoot+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %s", errOutside, rel)
	}
	return filepath.Join(dir, filepath.Base(clean)), nil
}
