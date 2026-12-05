// Package filesecrets implements ports.Secrets over ~/.grimoire/secrets.yaml
// (mode 0600, refused if group/world-accessible) and env: references
// (ADR-0012). Secret values never appear in errors or logs.
package filesecrets

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Store is the secrets file.
type Store struct {
	Path string
	mu   sync.Mutex
}

var _ ports.Secrets = (*Store)(nil)

// New returns a Store for path (normally ~/.grimoire/secrets.yaml).
func New(path string) *Store { return &Store{Path: path} }

type file struct {
	Version int               `yaml:"version"`
	Secrets map[string]string `yaml:"secrets"`
}

// ErrInsecure is returned when the secrets file is readable by others.
type ErrInsecure struct {
	Path string
	Mode fs.FileMode
}

func (e ErrInsecure) Error() string {
	return fmt.Sprintf("secrets file is readable by other users (mode %04o), so Grimoire refuses to use it. Fix: chmod 600 %s", e.Mode.Perm(), e.Path)
}

// ErrMissing is returned when a referenced secret doesn't exist.
var ErrMissing = errors.New("secret not set")

func (s *Store) load() (file, error) {
	f := file{Version: 1, Secrets: map[string]string{}}
	st, err := os.Stat(s.Path) // follows symlinks: the target's mode counts
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if st.Mode().Perm()&0o077 != 0 {
		return f, ErrInsecure{Path: s.Path, Mode: st.Mode()}
	}
	data, err := os.ReadFile(s.Path)
	if err != nil {
		return f, err
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		// Don't echo YAML errors: they can quote secret values.
		return f, fmt.Errorf("%s is not valid YAML (expected version + secrets map)", s.Path)
	}
	if f.Secrets == nil {
		f.Secrets = map[string]string{}
	}
	return f, nil
}

func (s *Store) save(f file) error {
	data, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	return fsstore.WriteFileAtomic(s.Path, data, 0o600)
}

// Get resolves a secrets: or env: reference.
func (s *Store) Get(ref string) (string, error) {
	r, err := integration.ParseRef(ref)
	if err != nil {
		return "", err
	}
	if r.Scheme == "env" {
		v := os.Getenv(r.Name)
		if v == "" {
			return "", fmt.Errorf("%w: environment variable %s is empty", ErrMissing, r.Name)
		}
		return v, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return "", err
	}
	v, ok := f.Secrets[r.Name]
	if !ok || v == "" {
		return "", fmt.Errorf("%w: %s in %s", ErrMissing, r.Name, s.Path)
	}
	return v, nil
}

// Set stores a secrets: reference (env: refs are read-only).
func (s *Store) Set(ref, value string) error {
	r, err := integration.ParseRef(ref)
	if err != nil {
		return err
	}
	if r.Scheme != "secrets" {
		return fmt.Errorf("can't write %s references", r.Scheme)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return err
	}
	f.Secrets[r.Name] = value
	return s.save(f)
}

// Delete removes a secrets: reference.
func (s *Store) Delete(ref string) error {
	r, err := integration.ParseRef(ref)
	if err != nil || r.Scheme != "secrets" {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := f.Secrets[r.Name]; !ok {
		return nil
	}
	delete(f.Secrets, r.Name)
	return s.save(f)
}
