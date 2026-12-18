package fsstore

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// CustomMarker is the sidecar file that marks a workflow folder as custom
// (ADR-0016). Only the install step writes it; this package only reads it.
const CustomMarker = ".custom.json"

// SchemaCustom is the schema of CustomMarker.
const SchemaCustom = "custom"

// maxMarkerBytes bounds the marker read; a real marker is about 16 bytes.
const maxMarkerBytes = 1024

// isCustom reports whether dir carries a valid custom marker. Anything else
// (missing, symlink, unreadable, malformed, "custom": false) is not custom.
func isCustom(dir string) bool {
	p := filepath.Join(dir, CustomMarker)
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxMarkerBytes+1))
	if err != nil || len(b) > maxMarkerBytes {
		return false
	}
	// Strict JSON first: the schema validator also accepts YAML spellings.
	return json.Valid(b) && ValidateYAML(SchemaCustom, b) == nil
}

// CustomWorkflows implements ports.WorkflowSource.
func (h *Home) CustomWorkflows() ([]ports.CustomWorkflow, error) {
	ids, err := listDirs(h.WorkflowsDir())
	if err != nil {
		return nil, err
	}
	builtin, err := builtinIDs()
	if err != nil {
		return nil, err
	}
	var out []ports.CustomWorkflow
	for _, id := range ids {
		if workflow.IsProtected(id) {
			continue // a home folder with a protected id is ignored, never "custom"
		}
		if isCustom(filepath.Join(h.WorkflowsDir(), id)) {
			out = append(out, ports.CustomWorkflow{ID: id, BuiltinClash: slices.Contains(builtin, id)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
