package fsstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/domain/plugin"
	"github.com/JuanD0958/grimoire/internal/ports"
)

var _ ports.RecommendationStore = (*Home)(nil)

var recMu sync.Mutex

type recFile struct {
	Version      int                        `yaml:"version"`
	Environments map[string]plugin.Analysis `yaml:"environments"`
}

func (h *Home) recPath() string { return filepath.Join(h.Root, "plugins", "recommendations.yaml") }

func (h *Home) loadRecs() (recFile, error) {
	f := recFile{Version: 1, Environments: map[string]plugin.Analysis{}}
	b, err := os.ReadFile(h.recPath())
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return recFile{Version: 1, Environments: map[string]plugin.Analysis{}}, nil // regenerable: start over
	}
	if f.Environments == nil {
		f.Environments = map[string]plugin.Analysis{}
	}
	return f, nil
}

// LoadAnalysis implements ports.RecommendationStore.
func (h *Home) LoadAnalysis(envID string) (plugin.Analysis, bool, error) {
	recMu.Lock()
	defer recMu.Unlock()
	f, err := h.loadRecs()
	if err != nil {
		return plugin.Analysis{}, false, err
	}
	a, ok := f.Environments[envID]
	return a, ok, nil
}

// SaveAnalysis implements ports.RecommendationStore.
func (h *Home) SaveAnalysis(a plugin.Analysis) error {
	recMu.Lock()
	defer recMu.Unlock()
	f, err := h.loadRecs()
	if err != nil {
		return err
	}
	f.Environments[a.EnvID] = a
	b, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(h.recPath()), 0o755); err != nil {
		return err
	}
	return WriteFileAtomic(h.recPath(), b, 0o644)
}
