package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func initHome(t *testing.T) *Home {
	t.Helper()
	h, err := NewHome(filepath.Join(t.TempDir(), "home"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil { // what start does once it holds the lock
		t.Fatal(err)
	}
	return h
}

func mark(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, CustomMarker), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIsCustom(t *testing.T) {
	cases := []struct {
		name, content string
		want          bool
	}{
		{"valid", `{"custom": true}`, true},
		{"false", `{"custom": false}`, false},
		{"string value", `{"custom": "true"}`, false},
		{"extra key", `{"custom": true, "x": 1}`, false},
		{"malformed", `{custom`, false},
		{"empty", ``, false},
		{"yaml spelling", "custom: true\n", false},
		{"trailing garbage", `{"custom": true} x`, false},
		{"oversized", `{"custom": true, "pad": "` + strings.Repeat("a", 2048) + `"}`, false},
		{"surrounding whitespace", "\n {\"custom\": true}\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			mark(t, dir, c.content)
			if got := isCustom(dir); got != c.want {
				t.Errorf("isCustom = %v, want %v", got, c.want)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		if isCustom(t.TempDir()) {
			t.Error("no marker must not be custom")
		}
	})
	t.Run("symlink", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(t.TempDir(), "m.json")
		_ = os.WriteFile(target, []byte(`{"custom": true}`), 0o644)
		if err := os.Symlink(target, filepath.Join(dir, CustomMarker)); err != nil {
			t.Skip("symlinks unavailable")
		}
		if isCustom(dir) {
			t.Error("a symlinked marker must not count")
		}
	})
}

// dirSnapshot returns rel → content of every file under dir.
func dirSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, _ := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[rel] = string(b)
		return nil
	})
	return out
}

func equalDirSnapshots(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func TestCustomFolderIsProtected(t *testing.T) {
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), "bug-fix")
	// Differs from the release, edited by hand, and marked custom.
	_ = os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte("version: 1\nid: bug-fix\nname: Mine\nstages: []\n"), 0o644)
	if s := states(t, h)["bug-fix"]; s.State != ports.BuiltinModified {
		t.Fatalf("unmarked should be modified: %+v", s)
	}
	mark(t, dir, `{"custom": true}`)
	before := dirSnapshot(t, dir)

	if _, ok := states(t, h)["bug-fix"]; ok {
		t.Error("custom folder reported by BuiltinStatus")
	}
	if _, err := h.UpdateBuiltin("bug-fix"); err == nil {
		t.Error("UpdateBuiltin replaced a custom folder")
	}
	if err := h.SeedWorkflows(); err != nil {
		t.Fatal(err)
	}
	if !equalDirSnapshots(before, dirSnapshot(t, dir)) {
		t.Error("custom folder changed")
	}
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), ".backup")); err == nil {
		t.Error("a backup was created")
	}
}

func TestCustomFolderIdenticalToBuiltinIsStillSkipped(t *testing.T) {
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), "bug-fix")
	mark(t, dir, `{"custom": true}`)
	if _, ok := states(t, h)["bug-fix"]; ok {
		t.Error("custom folder reported")
	}
	if _, err := h.UpdateBuiltin("bug-fix"); err == nil {
		t.Error("update accepted")
	}
}

// A marker that is invalid leaves today's behavior.
func TestInvalidMarkerKeepsBuiltinBehavior(t *testing.T) {
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), "bug-fix")
	_ = os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte("version: 1\nid: bug-fix\nname: Mine\nstages: []\n"), 0o644)
	mark(t, dir, `{"custom": false}`)
	if s := states(t, h)["bug-fix"]; s.State != ports.BuiltinModified {
		t.Errorf("want modified, got %+v", s)
	}
	if _, err := h.UpdateBuiltin("bug-fix"); err != nil {
		t.Errorf("unmarked update refused: %v", err)
	}
}

// A later release adds a built-in whose id equals a custom folder.
func TestLaterReleaseClashLeavesCustomUntouched(t *testing.T) {
	h := initHome(t)
	ids, _ := builtinIDs()
	id := ids[0]
	dir := filepath.Join(h.WorkflowsDir(), id)
	// The folder is the developer's own: replace its content and mark it.
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte("version: 1\nid: "+id+"\nname: Mine\nstages: []\n"), 0o644)
	mark(t, dir, `{"custom": true}`)
	before := dirSnapshot(t, dir)

	if err := h.SeedWorkflows(); err != nil {
		t.Fatal(err)
	}
	if _, ok := states(t, h)[id]; ok {
		t.Error("clash reported as a built-in update")
	}
	if _, err := h.UpdateBuiltin(id); err == nil {
		t.Error("update accepted")
	}
	if !equalDirSnapshots(before, dirSnapshot(t, dir)) {
		t.Error("custom folder changed")
	}
	cw, err := h.CustomWorkflows()
	if err != nil {
		t.Fatal(err)
	}
	if len(cw) != 1 || cw[0].ID != id || !cw[0].BuiltinClash {
		t.Errorf("CustomWorkflows = %+v", cw)
	}
}

func TestCustomWorkflowsNoClash(t *testing.T) {
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), "my-flow")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte("version: 1\nid: my-flow\n"), 0o644)
	mark(t, dir, `{"custom": true}`)
	cw, _ := h.CustomWorkflows()
	if len(cw) != 1 || cw[0].ID != "my-flow" || cw[0].BuiltinClash {
		t.Errorf("CustomWorkflows = %+v", cw)
	}
	// Built-ins without a marker are not custom.
	if len(cw) != 1 {
		t.Errorf("built-ins listed as custom: %+v", cw)
	}
}

func TestClashesPerIDInOrderAndClearedByRename(t *testing.T) {
	h := initHome(t)
	all, _ := builtinIDs()
	var ids []string
	for _, id := range all {
		if !strings.HasPrefix(id, "_") { // _protocols is shared content, not a workflow
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 {
		t.Skip("needs two built-ins")
	}
	for _, id := range ids[:2] {
		mark(t, filepath.Join(h.WorkflowsDir(), id), `{"custom": true}`)
	}
	cw, _ := h.CustomWorkflows()
	if len(cw) != 2 || !cw[0].BuiltinClash || !cw[1].BuiltinClash || cw[0].ID >= cw[1].ID {
		t.Fatalf("want two clashes in id order, got %+v", cw)
	}
	// Renaming one to an unused id clears its clash.
	old := filepath.Join(h.WorkflowsDir(), cw[0].ID)
	if err := os.Rename(old, filepath.Join(h.WorkflowsDir(), "renamed-flow")); err != nil {
		t.Fatal(err)
	}
	cw, _ = h.CustomWorkflows()
	clashes := 0
	for _, c := range cw {
		if c.BuiltinClash {
			clashes++
		}
		if c.ID == "renamed-flow" && c.BuiltinClash {
			t.Error("renamed workflow still clashes")
		}
	}
	if clashes != 1 {
		t.Errorf("want 1 clash after rename, got %+v", cw)
	}
}
