package fsstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
)

// Home is the global Grimoire directory (~/.grimoire, or $GRIMOIRE_HOME).
type Home struct {
	Root     string
	defaults config.Settings
	// faultAt is a test seam: Commit calls it before each step and aborts
	// the step with its error.
	faultAt func(step string) error
	// protectedErr is why the runtime copy of the protected workflows could
	// not be written at start (nil when it was). It never stops start: the
	// protected workflows report it when loaded (spec R2.S6). It is set by
	// SyncProtected, which runs under the single-instance lock, not by Init.
	protectedErr error
	// protectedSynced is false until SyncProtected has run (its zero value
	// is "not synced", so a Home built as a literal is safe too): a Home that
	// never synced must not serve whatever copy happens to be on disk.
	protectedSynced bool
}

// NewHome returns a Home rooted at root (must be absolute). defaults are the
// settings written by Init when settings.yaml doesn't exist yet.
func NewHome(root string, defaults config.Settings) (*Home, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("grimoire home %q must be absolute", root)
	}
	return &Home{Root: filepath.Clean(root), defaults: defaults}, nil
}

// DefaultHomeDir returns $GRIMOIRE_HOME or ~/.grimoire.
func DefaultHomeDir() (string, error) {
	if h := os.Getenv("GRIMOIRE_HOME"); h != "" {
		return filepath.Abs(ExpandHome(h))
	}
	u, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(u, ".grimoire"), nil
}

// ExpandHome expands a leading "~/" using the user's home directory.
func ExpandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if u, err := os.UserHomeDir(); err == nil {
			return filepath.Join(u, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// Paths inside Home.
func (h *Home) SettingsPath() string     { return filepath.Join(h.Root, "config", "settings.yaml") }
func (h *Home) RepositoriesPath() string { return filepath.Join(h.Root, "config", "repositories.yaml") }
func (h *Home) LockPath() string         { return filepath.Join(h.Root, "runtime", "grimoire.lock") }
func (h *Home) LogPath() string          { return filepath.Join(h.Root, "logs", "grimoire.log") }

// Init creates the ~/.grimoire tree (0700) and default config files. Existing
// files are never overwritten. It reports whether this was a first run.
func (h *Home) Init() (firstRun bool, err error) {
	if _, err := os.Stat(h.Root); errors.Is(err, fs.ErrNotExist) {
		firstRun = true
	}
	for _, d := range []string{"", "config", "workflows", "plugins", "knowledge", "worktrees", "runtime", "cache", "logs"} {
		p, err := SafeJoin(h.Root, d)
		if err != nil {
			return firstRun, err
		}
		if err := os.MkdirAll(p, 0o700); err != nil {
			return firstRun, err
		}
	}
	_ = os.Chmod(h.Root, 0o700)
	if _, err := os.Stat(h.SettingsPath()); errors.Is(err, fs.ErrNotExist) {
		if err := WriteYAML(h.SettingsPath(), SchemaSettings, h.defaults, 0o600); err != nil {
			return firstRun, err
		}
	}
	if err := h.SeedWorkflows(); err != nil {
		return firstRun, err
	}
	if _, err := os.Stat(h.RepositoriesPath()); errors.Is(err, fs.ErrNotExist) {
		reg := environment.Registry{Version: environment.RegistryVersion, Environments: []environment.Environment{}}
		if err := WriteYAML(h.RepositoriesPath(), SchemaRepositories, reg, 0o600); err != nil {
			return firstRun, err
		}
	}
	return firstRun, nil
}

// LoadSettings implements ports.SettingsStore. Keys missing from the file
// keep their default values, so hand-edited partial files work.
func (h *Home) LoadSettings() (config.Settings, error) {
	s := h.defaults
	if err := ReadYAML(h.SettingsPath(), SchemaSettings, &s); err != nil {
		return s, err
	}
	return s, s.Validate()
}

// LoadRegistry implements ports.EnvironmentStore.
func (h *Home) LoadRegistry() (environment.Registry, error) {
	var r environment.Registry
	if err := ReadYAML(h.RepositoriesPath(), SchemaRepositories, &r); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return environment.Registry{Version: environment.RegistryVersion}, nil
		}
		return r, err
	}
	return r, nil
}

// SaveRegistry implements ports.EnvironmentStore.
func (h *Home) SaveRegistry(r environment.Registry) error {
	if r.Version == 0 {
		r.Version = environment.RegistryVersion
	}
	if r.Environments == nil {
		r.Environments = []environment.Environment{}
	}
	return WriteYAML(h.RepositoriesPath(), SchemaRepositories, r, 0o600)
}

func projectRoot(repo string) string { return filepath.Join(filepath.Clean(repo), ".grimoire") }

// ProjectExists implements ports.EnvironmentStore.
func (h *Home) ProjectExists(repo string) (bool, error) {
	p, err := SafeJoin(projectRoot(repo), "project.yaml")
	if err != nil {
		return false, err
	}
	_, err = os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// InitProject implements ports.EnvironmentStore. All writes are confined to
// <repo>/.grimoire via SafeJoin; existing files are left untouched.
func (h *Home) InitProject(repo string, p environment.ProjectConfig) error {
	root := projectRoot(repo)
	for _, d := range []string{"", "memory", "tasks", "workflows"} {
		dir, err := SafeJoin(root, d)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	projectPath, err := SafeJoin(root, "project.yaml")
	if err != nil {
		return err
	}
	if _, err := os.Stat(projectPath); errors.Is(err, fs.ErrNotExist) {
		if err := WriteYAML(projectPath, SchemaProject, p, 0o644); err != nil {
			return err
		}
	}
	return fs.WalkDir(assets.Templates, "templates/memory", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		dst, err := SafeJoin(root, "memory", path.Base(name))
		if err != nil {
			return err
		}
		if _, err := os.Stat(dst); err == nil {
			return nil
		}
		data, err := assets.Templates.ReadFile(name)
		if err != nil {
			return err
		}
		return WriteFileAtomic(dst, data, 0o644)
	})
}

// LoadProject implements ports.EnvironmentStore.
func (h *Home) LoadProject(repo string) (environment.ProjectConfig, error) {
	var p environment.ProjectConfig
	path, err := SafeJoin(projectRoot(repo), "project.yaml")
	if err != nil {
		return p, err
	}
	return p, ReadYAML(path, SchemaProject, &p)
}
