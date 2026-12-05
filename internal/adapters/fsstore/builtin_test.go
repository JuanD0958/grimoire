package fsstore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func states(t *testing.T, h *Home) map[string]ports.BuiltinStatus {
	t.Helper()
	ss, err := h.BuiltinStatus()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]ports.BuiltinStatus{}
	for _, s := range ss {
		out[s.ID] = s
	}
	return out
}

func TestBuiltinStatusAndUpdate(t *testing.T) {
	h, _ := NewHome(filepath.Join(t.TempDir(), "home"), config.Defaults("rt", nil))
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	for id, s := range states(t, h) {
		if s.State != ports.BuiltinCurrent {
			t.Errorf("%s fresh: %+v", id, s)
		}
	}
	dir := filepath.Join(h.WorkflowsDir(), "bug-fix")
	if _, err := os.Stat(filepath.Join(dir, BuiltinManifest)); err != nil {
		t.Fatal("manifest not written")
	}
	wf := filepath.Join(dir, "workflow.yaml")

	// Outdated: the file matches what an older release seeded (manifest).
	old := []byte("version: 1\nid: bug-fix\nname: Old\nstages: []\n")
	_ = os.WriteFile(wf, old, 0o644)
	var m manifest
	b, _ := os.ReadFile(filepath.Join(dir, BuiltinManifest))
	_ = json.Unmarshal(b, &m)
	m.Files["workflow.yaml"] = sha(old)
	b, _ = json.Marshal(m)
	_ = os.WriteFile(filepath.Join(dir, BuiltinManifest), b, 0o644)
	if s := states(t, h)["bug-fix"]; s.State != ports.BuiltinOutdated || strings.Join(s.Changed, ",") != "workflow.yaml" {
		t.Errorf("outdated: %+v", s)
	}

	// Modified: edited by the user.
	_ = os.WriteFile(wf, []byte("version: 1\nid: bug-fix\nname: Mine\nstages: []\n"), 0o644)
	if s := states(t, h)["bug-fix"]; s.State != ports.BuiltinModified {
		t.Errorf("modified: %+v", s)
	}
	backup, err := h.UpdateBuiltin("bug-fix")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(backup, "workflow.yaml")); !strings.Contains(string(b), "Mine") {
		t.Errorf("backup missing the user's version: %q", b)
	}
	if s := states(t, h)["bug-fix"]; s.State != ports.BuiltinCurrent {
		t.Errorf("after update: %+v", s)
	}
	// The backup folder isn't listed as a workflow.
	ids, _ := h.ListGlobalWorkflows()
	for _, id := range ids {
		if strings.HasPrefix(id, ".") || strings.HasPrefix(id, "_") {
			t.Errorf("listed %s", id)
		}
	}
	if _, err := h.UpdateBuiltin("../x"); err == nil {
		t.Error("non built-in accepted")
	}
}
