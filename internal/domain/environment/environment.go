// Package environment holds the Environment aggregate (one registered git repo),
// the registry of environments, and the per-repo project configuration.
// Pure: no I/O.
package environment

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// RegistryVersion is the current schema version of repositories.yaml.
const RegistryVersion = 1

// Environment is one registered git repository (its main checkout).
type Environment struct {
	ID           string    `yaml:"id"`
	Path         string    `yaml:"path"`
	RegisteredAt time.Time `yaml:"registered_at"`
}

// Registry is the list of registered environments (repositories.yaml).
type Registry struct {
	Version      int           `yaml:"version"`
	Environments []Environment `yaml:"environments"`
	LastUsed     string        `yaml:"last_used,omitempty"`
}

var (
	// ErrAlreadyRegistered is returned when a repo path is registered twice.
	ErrAlreadyRegistered = errors.New("repository is already registered")
	// ErrInvalidID is returned for an environment id that is not a slug.
	ErrInvalidID = errors.New("invalid environment id")
	// ErrNotFound is returned when an environment id is unknown.
	ErrNotFound = errors.New("environment not found")
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// ValidID reports whether id is a valid environment slug.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Slug turns a directory name into an environment id: lowercase ASCII letters,
// digits and dashes. Falls back to "repo" when nothing usable remains.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		default:
			if b.Len() > 0 && !dash {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > 63 {
		s = strings.Trim(s[:63], "-")
	}
	if s == "" {
		return "repo"
	}
	return s
}

// Get returns the environment with the given id.
func (r Registry) Get(id string) (Environment, bool) {
	for _, e := range r.Environments {
		if e.ID == id {
			return e, true
		}
	}
	return Environment{}, false
}

// ByPath returns the environment registered for the given main-checkout path.
func (r Registry) ByPath(path string) (Environment, bool) {
	clean := filepath.Clean(path)
	for _, e := range r.Environments {
		if filepath.Clean(e.Path) == clean {
			return e, true
		}
	}
	return Environment{}, false
}

// UniqueID returns base, or base-2, base-3, … if base is taken.
func (r Registry) UniqueID(base string) string {
	id := base
	for n := 2; ; n++ {
		if _, taken := r.Get(id); !taken {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
}

// Add registers e. It rejects duplicate paths and ids and invalid ids.
func (r *Registry) Add(e Environment) error {
	if !ValidID(e.ID) {
		return fmt.Errorf("%w: %q", ErrInvalidID, e.ID)
	}
	if existing, ok := r.ByPath(e.Path); ok {
		return fmt.Errorf("%w as %q", ErrAlreadyRegistered, existing.ID)
	}
	if _, ok := r.Get(e.ID); ok {
		return fmt.Errorf("%w: id %q is taken", ErrAlreadyRegistered, e.ID)
	}
	if r.Version == 0 {
		r.Version = RegistryVersion
	}
	r.Environments = append(r.Environments, e)
	return nil
}

// SetLastUsed records id as the last-used environment.
func (r *Registry) SetLastUsed(id string) error {
	if _, ok := r.Get(id); !ok {
		return fmt.Errorf("%w: %q", ErrNotFound, id)
	}
	r.LastUsed = id
	return nil
}

// Detect finds the environment that contains cwd: either inside the main
// checkout, or inside one of its task worktrees at <worktreeRoot>/<env-id>/.
// The deepest matching main checkout wins (nested repos).
func (r Registry) Detect(cwd, worktreeRoot string) (Environment, bool) {
	cwd = filepath.Clean(cwd)
	var best Environment
	found := false
	for _, e := range r.Environments {
		if within(cwd, e.Path) && (!found || len(e.Path) > len(best.Path)) {
			best, found = e, true
		}
	}
	if found {
		return best, true
	}
	if worktreeRoot != "" {
		for _, e := range r.Environments {
			if within(cwd, filepath.Join(worktreeRoot, e.ID)) {
				return e, true
			}
		}
	}
	return Environment{}, false
}

// within reports whether path is root or inside root.
func within(path, root string) bool {
	root = filepath.Clean(root)
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
