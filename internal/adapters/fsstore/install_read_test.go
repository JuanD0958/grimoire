package fsstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func TestLintSnapshot(t *testing.T) {
	h := newTestHome(t)
	good := snap(v1Files()).With("stages/one/instructions.md", []byte("Write one.md.\n"))
	findings, err := h.LintSnapshot(good)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if f.Severity == workflow.SeverityError {
			t.Errorf("unexpected error finding: %+v", f)
		}
	}
	// A listed stage with no folder is a lint error.
	broken := snap(map[string]string{"workflow.yaml": v1Files()["workflow.yaml"]})
	findings, err = h.LintSnapshot(broken)
	if err != nil {
		t.Fatal(err)
	}
	errs := 0
	for _, f := range findings {
		if f.Severity == workflow.SeverityError {
			errs++
		}
	}
	if errs == 0 {
		t.Error("a missing stage folder must be an error finding")
	}
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), StagingDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("lint must clean up its staging folder")
	}
}

func TestInstalled(t *testing.T) {
	h := newTestHome(t)
	got, err := h.Installed("hot")
	if err != nil || got.Exists {
		t.Fatalf("missing: %+v %v", got, err)
	}
	firstInstall(t, h)
	got, err = h.Installed("hot")
	if err != nil || !got.Exists || !got.Custom || !got.HasIndex {
		t.Fatalf("installed: %+v %v", got, err)
	}
	if got.Version != "1.0.0" || len(got.Stages) != 1 || got.Stages[0] != "one" {
		t.Errorf("meta: %q %v", got.Version, got.Stages)
	}
	if _, ok := got.Snapshot.File(CustomMarker); ok {
		t.Error("the marker must not be part of the snapshot")
	}
	if len(got.Index) != 1 {
		t.Errorf("index: %+v", got.Index)
	}
}

func TestInstalledUnmarkedAndOddFolders(t *testing.T) {
	h := newTestHome(t)
	writeTree(t, filepath.Join(h.WorkflowsDir(), "copy"), v1Files())
	got, err := h.Installed("copy")
	if err != nil || !got.Exists || got.Custom {
		t.Errorf("unmarked: %+v %v", got, err)
	}
	// A symlink under the id is never custom, even to a marked folder.
	firstInstall(t, h)
	if err := os.Symlink(filepath.Join(h.WorkflowsDir(), "hot"), filepath.Join(h.WorkflowsDir(), "alias")); err != nil {
		t.Fatal(err)
	}
	got, err = h.Installed("alias")
	if err != nil || !got.Exists || got.Custom {
		t.Errorf("symlink: %+v %v", got, err)
	}
	// Non-semver versions come back as written.
	writeTree(t, filepath.Join(h.WorkflowsDir(), "odd"), map[string]string{"workflow.yaml": "version: 1\nid: odd\nworkflow_version: 2\n"})
	got, _ = h.Installed("odd")
	if got.Version != "2" {
		t.Errorf("version: %q", got.Version)
	}
	if _, err := h.Installed("../x"); err == nil {
		t.Error("bad id must be refused")
	}
}

func TestInstalledCorruptIndex(t *testing.T) {
	h := newTestHome(t)
	firstInstall(t, h)
	writeIndex(t, h, "hot", "versions: [\n")
	if _, err := h.Installed("hot"); !errors.Is(err, ports.ErrBadHistory) {
		t.Errorf("want ErrBadHistory, got %v", err)
	}
}

func TestHistoryVersion(t *testing.T) {
	h := newTestHome(t)
	firstInstall(t, h)
	idx := []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}
	if _, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx}); err != nil {
		t.Fatal(err)
	}
	s, err := h.HistoryVersion("hot", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := s.File("workflow.yaml"); string(b) != v1Files()["workflow.yaml"] {
		t.Errorf("history content: %q", b)
	}
	for _, bad := range []string{"../1.0.0", "", "nope", "a/b"} {
		if _, err := h.HistoryVersion("hot", bad); err == nil {
			t.Errorf("%q must fail", bad)
		}
	}
}
