package fsstore

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Folders under the workflows root that are not workflows. Neither has a
// top-level workflow.yaml, so listing never reports them.
const (
	// HistoryDir holds .history/<id>/<version>/ and .history/<id>/index.yaml.
	HistoryDir = ".history"
	// StagingDir holds transient install folders.
	StagingDir = ".staging"
	// HistoryIndex is the index file name inside .history/<id>/.
	HistoryIndex = "index.yaml"
	// SchemaHistoryIndex is the schema of HistoryIndex.
	SchemaHistoryIndex = "history-index"
)

type historyFile struct {
	Versions []workflow.HistoryEntry `yaml:"versions"`
}

// ErrBadHistory is returned when an index.yaml is unreadable or invalid.
var ErrBadHistory = ports.ErrBadHistory

// checkID rejects ids that are not one safe path element: SafeJoin only
// keeps paths inside the workflows root, and "../x" would still stay in it.
func checkID(id string) error {
	if !workflow.ValidID(id) {
		return fmt.Errorf("%w: invalid workflow id %q", ErrOutsideRoot, id)
	}
	return nil
}

func (h *Home) historyPath(id string, elems ...string) (string, error) {
	if err := checkID(id); err != nil {
		return "", err
	}
	return SafeJoin(h.WorkflowsDir(), append([]string{HistoryDir, id}, elems...)...)
}

// encodeIndex validates and encodes entries (newest first).
func encodeIndex(entries []workflow.HistoryEntry) ([]byte, error) {
	b, err := yaml.Marshal(historyFile{Versions: entries})
	if err != nil {
		return nil, err
	}
	if err := ValidateYAML(SchemaHistoryIndex, b); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadHistory, err)
	}
	return b, nil
}

// readIndex reads .history/<id>/index.yaml. exists is false when there is no
// index yet.
func (h *Home) readIndex(id string) (entries []workflow.HistoryEntry, exists bool, err error) {
	p, err := h.historyPath(id, HistoryIndex)
	if err != nil {
		return nil, false, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if err := ValidateYAML(SchemaHistoryIndex, b); err != nil {
		return nil, true, fmt.Errorf("%w: %s: %w", ErrBadHistory, p, err)
	}
	var f historyFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, true, fmt.Errorf("%w: %s: %w", ErrBadHistory, p, err)
	}
	return f.Versions, true, nil
}
