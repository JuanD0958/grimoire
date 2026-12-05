// Package reposcan collects the facts Plugin Intelligence needs from a
// repository: file paths (bounded walk), manifest contents and git remotes.
// It only reads files.
package reposcan

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/JuanD0958/grimoire/internal/domain/plugin"
)

// MaxFiles bounds the walk on huge repositories.
const MaxFiles = 50000

// maxManifest bounds how much of a manifest is read.
const maxManifest = 512 << 10

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "dist": true, "build": true, "target": true,
	".venv": true, "venv": true, "__pycache__": true, ".terraform": true, ".grimoire": true,
	".idea": true, ".next": true, ".cache": true, "coverage": true, "Pods": true,
}

// Scanner implements ports.RepoScanner.
type Scanner struct{}

// Scan walks root (the main checkout).
func (Scanner) Scan(ctx context.Context, root string) (plugin.RepoFacts, error) {
	f := plugin.RepoFacts{Files: map[string]string{}}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // unreadable entries are skipped
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if len(f.Paths) >= MaxFiles {
			return filepath.SkipAll
		}
		f.Paths = append(f.Paths, rel)
		if slices.Contains(plugin.Manifests, d.Name()) && strings.Count(rel, "/") <= plugin.MaxManifestDepth {
			if b, err := readLimited(p); err == nil {
				f.Files[rel] = string(b)
			}
		}
		return nil
	})
	if err != nil {
		return f, err
	}
	f.Remotes = remotes(filepath.Join(root, ".git", "config"))
	return f, nil
}

func readLimited(p string) ([]byte, error) {
	fh, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	buf := make([]byte, maxManifest)
	n, err := fh.Read(buf)
	if n == 0 && err != nil {
		return nil, err
	}
	return buf[:n], nil
}

// remotes reads `url = …` lines from a git config file.
func remotes(gitConfig string) []string {
	fh, err := os.Open(gitConfig)
	if err != nil {
		return nil
	}
	defer fh.Close()
	var out []string
	sc := bufio.NewScanner(fh)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == "url" {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}
