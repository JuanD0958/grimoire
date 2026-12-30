package fsstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// tree returns every path under root (folders with a trailing slash) with
// file contents, to compare whole trees byte for byte.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func sameTree(t *testing.T, a, b map[string]string) {
	t.Helper()
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			t.Errorf("tree differs at %s", k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			t.Errorf("unexpected %s", k)
		}
	}
}

func snap(files map[string]string) workflow.Snapshot {
	var fs []workflow.File
	for p, c := range files {
		fs = append(fs, workflow.File{Path: p, Data: []byte(c)})
	}
	return workflow.NewSnapshot(fs)
}

func entry(v, note string) workflow.HistoryEntry {
	return workflow.HistoryEntry{Version: v, Date: "2026-12-17T10:00:00Z", Hash: hash64, Note: note}
}

func v1Files() map[string]string {
	return map[string]string{
		"workflow.yaml":         "version: 1\nid: hot\nname: Hot\nworkflow_version: 1.0.0\nstages: [one]\n",
		"stages/one/stage.yaml": draftStageYAML,
	}
}

func v2Files() map[string]string {
	f := v1Files()
	f["workflow.yaml"] = "version: 1\nid: hot\nname: Hot\nworkflow_version: 1.0.1\nstages: [one]\n"
	f["stages/one/instructions.md"] = "v2\n"
	return f
}

func firstInstall(t *testing.T, h *Home) {
	t.Helper()
	if _, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v1Files()), Version: "1.0.0", Index: []workflow.HistoryEntry{entry("1.0.0", "first")}}); err != nil {
		t.Fatal(err)
	}
}

func TestCommitNewWorkflowOnFreshHome(t *testing.T) {
	h := newTestHome(t)
	if err := os.RemoveAll(filepath.Join(h.WorkflowsDir(), HistoryDir)); err != nil {
		t.Fatal(err)
	}
	firstInstall(t, h)
	dir := filepath.Join(h.WorkflowsDir(), "hot")
	if !isCustom(dir) {
		t.Error("the marker must be written and valid")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "stages/one/stage.yaml")); string(b) != draftStageYAML {
		t.Errorf("stage file: %q", b)
	}
	idx, exists, err := h.readIndex("hot")
	if err != nil || !exists || len(idx) != 1 || idx[0].Version != "1.0.0" {
		t.Errorf("index: %+v %v %v", idx, exists, err)
	}
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), StagingDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("staging must be gone")
	}
	ids, _ := h.ListGlobalWorkflows()
	if !contains(ids, "hot") {
		t.Errorf("hot must list: %v", ids)
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestCommitEditMovesPreviousIntoHistory(t *testing.T) {
	h := newTestHome(t)
	firstInstall(t, h)
	idx := []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}
	if _, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx}); err != nil {
		t.Fatal(err)
	}
	hist := filepath.Join(h.WorkflowsDir(), HistoryDir, "hot", "1.0.0")
	if b, _ := os.ReadFile(filepath.Join(hist, "workflow.yaml")); string(b) != v1Files()["workflow.yaml"] {
		t.Errorf("history copy: %q", b)
	}
	if _, err := os.Stat(filepath.Join(hist, CustomMarker)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("history must not keep the marker")
	}
	if b, _ := os.ReadFile(filepath.Join(h.WorkflowsDir(), "hot", "stages/one/instructions.md")); string(b) != "v2\n" {
		t.Errorf("installed: %q", b)
	}
	got, _, _ := h.readIndex("hot")
	if len(got) != 2 || got[0].Version != "1.0.1" {
		t.Errorf("index: %+v", got)
	}
	ids, _ := h.ListGlobalWorkflows()
	if len(ids) != 1+countBuiltins(t, ids)+len(workflow.ProtectedIDs()) { // the custom "hot" + built-ins + protected
		t.Errorf(".history must not list as a workflow: %v", ids)
	}
}

func countBuiltins(t *testing.T, ids []string) int {
	t.Helper()
	b, err := builtinIDs()
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, id := range ids {
		if contains(b, id) {
			n++
		}
	}
	return n
}

func TestCommitFaultAtEveryStepChangesNothing(t *testing.T) {
	for _, edit := range []bool{false, true} {
		for _, step := range []string{stepStage, stepHistory, stepSwap, stepIndex} {
			if !edit && step == stepHistory {
				continue // a new workflow has no history step
			}
			h := newTestHome(t)
			c := ports.InstallCommit{ID: "hot", Files: snap(v1Files()), Version: "1.0.0", Index: []workflow.HistoryEntry{entry("1.0.0", "first")}}
			if edit {
				firstInstall(t, h)
				c = ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0",
					Index: []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}}
			}
			before := tree(t, h.WorkflowsDir())
			boom := errors.New("disk full")
			h.faultAt = func(s string) error {
				if s == step {
					return boom
				}
				return nil
			}
			_, err := h.Commit(c)
			if !errors.Is(err, boom) {
				t.Errorf("edit=%v step=%s: want the injected error, got %v", edit, step, err)
			}
			sameTree(t, before, tree(t, h.WorkflowsDir()))
			if edit {
				if !isCustom(filepath.Join(h.WorkflowsDir(), "hot")) {
					t.Errorf("step %s: previous version lost its marker", step)
				}
				if l, err := h.LoadGlobalWorkflow("hot"); err != nil || l.Def.ID != "hot" {
					t.Errorf("step %s: previous version must still load: %v", step, err)
				}
			}
			// A retry after the fault works.
			h.faultAt = nil
			if _, err := h.Commit(c); err != nil {
				t.Errorf("edit=%v step=%s: retry: %v", edit, step, err)
			}
		}
	}
}

func TestCommitInterruptedLeavesNoHalfWrittenFolder(t *testing.T) {
	h := newTestHome(t)
	// Simulate a crash after staging: debris in .staging, nothing at the id.
	debris := filepath.Join(h.WorkflowsDir(), StagingDir, "hot-123", "new")
	writeTree(t, debris, map[string]string{"workflow.yaml": "id: hot\n"})
	ids, _ := h.ListGlobalWorkflows()
	if contains(ids, "hot") {
		t.Fatal("staging debris must not list as a workflow")
	}
	if _, err := h.LoadGlobalWorkflow("hot"); err == nil {
		t.Error("nothing is installed under the id")
	}
	// The next install clears the debris.
	firstInstall(t, h)
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), StagingDir)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("stale staging must be removed")
	}
}

func TestCommitPrunesAndWarnsOnFailure(t *testing.T) {
	h := newTestHome(t)
	firstInstall(t, h)
	old := filepath.Join(h.WorkflowsDir(), HistoryDir, "hot", "0.9.0")
	writeTree(t, old, map[string]string{"workflow.yaml": "x"})
	idx := []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}
	w, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx, Prune: []string{"0.9.0"}})
	if err != nil || len(w) != 0 {
		t.Fatalf("commit: %v %v", w, err)
	}
	if _, err := os.Stat(old); !errors.Is(err, fs.ErrNotExist) {
		t.Error("pruned folder must be removed")
	}
	// A prune that cannot work is a warning, never an error. The name is
	// refused by SafeJoin's id-less path rules via a non-empty read-only dir.
	hard := filepath.Join(h.WorkflowsDir(), HistoryDir, "hot", "0.8.0")
	writeTree(t, hard, map[string]string{"workflow.yaml": "x"})
	if err := os.Chmod(hard, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(hard, 0o700) })
	idx = []workflow.HistoryEntry{entry("1.0.2", "third"), entry("1.0.1", "second")}
	w, err = h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v1Files()), Version: "1.0.0", PreviousDir: "1.0.1", Index: idx, Prune: []string{"0.8.0"}})
	if err != nil {
		t.Fatalf("prune failure must not fail the install: %v", err)
	}
	if os.Geteuid() != 0 && (len(w) != 1 || !strings.Contains(w[0], "0.8.0")) {
		t.Errorf("want one warning naming 0.8.0, got %v", w)
	}
}

func TestCommitRefusesExistingHistoryFolderAndBadIDs(t *testing.T) {
	h := newTestHome(t)
	firstInstall(t, h)
	writeTree(t, filepath.Join(h.WorkflowsDir(), HistoryDir, "hot", "1.0.0"), map[string]string{"workflow.yaml": "x"})
	before := tree(t, h.WorkflowsDir())
	idx := []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}
	if _, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx}); err == nil {
		t.Error("an existing history folder must not be overwritten")
	}
	sameTree(t, before, tree(t, h.WorkflowsDir()))
	for _, id := range []string{"../x", "", "a/b", ".history", "_protocols"} {
		if _, err := h.Commit(ports.InstallCommit{ID: id, Files: snap(v1Files()), Version: "1.0.0", Index: idx[:1]}); err == nil {
			t.Errorf("id %q must be refused", id)
		}
	}
	// A snapshot path escaping the folder is refused before the swap.
	bad := snap(v1Files()).With("../../escape.md", []byte("x"))
	if _, err := h.Commit(ports.InstallCommit{ID: "other", Files: bad, Version: "1.0.0", Index: idx[:1]}); err == nil {
		t.Error("escaping snapshot path must be refused")
	}
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), "other")); err == nil {
		t.Error("nothing may be installed after a refused path")
	}
}

func TestCommitChecksTheStampedVersion(t *testing.T) {
	h := newTestHome(t)
	before := tree(t, h.WorkflowsDir())
	for _, v := range []string{"", "9.9.9"} {
		_, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v1Files()), Version: v, Index: []workflow.HistoryEntry{entry("1.0.0", "x")}})
		if err == nil {
			t.Errorf("version %q: a workflow.yaml that does not carry the version must be refused", v)
		}
	}
	sameTree(t, before, tree(t, h.WorkflowsDir()))
}

// M1: a failed placement must not delete a folder that appeared at the
// target after the install looked.
func TestCommitRollbackKeepsAFolderItDidNotPlace(t *testing.T) {
	h := newBareHome(t)
	target := filepath.Join(h.WorkflowsDir(), "hot")
	h.faultAt = func(step string) error {
		if step == stepSwap { // the id was free when Commit looked; now it is not
			writeTree(t, target, map[string]string{"mine.md": "the developer's file"})
		}
		return nil
	}
	_, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v1Files()), Version: "1.0.0", Index: []workflow.HistoryEntry{entry("1.0.0", "first")}})
	if err == nil {
		t.Fatal("placing over a non-empty folder must fail")
	}
	if b, rerr := os.ReadFile(filepath.Join(target, "mine.md")); rerr != nil || string(b) != "the developer's file" {
		t.Errorf("the folder that was already there must survive the rollback: %v %q", rerr, b)
	}
}

// L2: Commit refuses to replace a symlink or a file.
func TestCommitRefusesNonDirectoryTarget(t *testing.T) {
	h := newBareHome(t)
	elsewhere := filepath.Join(t.TempDir(), "real")
	writeTree(t, elsewhere, map[string]string{"workflow.yaml": "x"})
	if err := os.Symlink(elsewhere, filepath.Join(h.WorkflowsDir(), "hot")); err != nil {
		t.Fatal(err)
	}
	idx := []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}
	if _, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx}); err == nil {
		t.Error("a symlink at the target must be refused")
	}
	if fi, err := os.Lstat(filepath.Join(h.WorkflowsDir(), "hot")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink must be untouched")
	}
	if b, _ := os.ReadFile(filepath.Join(elsewhere, "workflow.yaml")); string(b) != "x" {
		t.Error("the folder behind the symlink must be untouched")
	}
}

// N3: when the previous version cannot be put back, nothing is deleted and
// the error says where it is.
func TestCommitKeepsThePreviousVersionWhenRollbackFails(t *testing.T) {
	h := newBareHome(t)
	firstInstall(t, h)
	target := filepath.Join(h.WorkflowsDir(), "hot")
	h.faultAt = func(step string) error {
		switch step {
		case stepIndex:
			return errors.New("disk full")
		case stepRollback: // after the new folder was removed, something takes its place
			writeTree(t, target, map[string]string{"mine.md": "the developer's file"})
		}
		return nil
	}
	idx := []workflow.HistoryEntry{entry("1.0.1", "second"), entry("1.0.0", "first")}
	_, err := h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx})
	if err == nil || !strings.Contains(err.Error(), "rollback failed") || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("want the original and the rollback error, got %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(target, "mine.md")); string(b) != "the developer's file" {
		t.Error("the folder that took the target's place must survive")
	}
	// The error points at the history copy, which is intact, and says that
	// the work folder is temporary.
	msg := err.Error()
	histDir := filepath.Join(h.WorkflowsDir(), HistoryDir, "hot", "1.0.0")
	if !strings.Contains(msg, "kept in "+histDir) || !strings.Contains(msg, "is temporary") {
		t.Fatalf("the error must name the history copy and call the work folder temporary: %v", err)
	}
	if b, rerr := os.ReadFile(filepath.Join(histDir, "workflow.yaml")); rerr != nil || string(b) != v1Files()["workflow.yaml"] {
		t.Errorf("history copy %s: %v %q", histDir, rerr, b)
	}
	// The next install does not erase it, and its refusal says what to do.
	h.faultAt = nil
	_, err = h.Commit(ports.InstallCommit{ID: "hot", Files: snap(v2Files()), Version: "1.0.1", PreviousDir: "1.0.0", Index: idx})
	if err == nil || !strings.Contains(err.Error(), "restore from it or remove it") {
		t.Errorf("the retry must refuse with a hint: %v", err)
	}
	if _, rerr := os.Stat(filepath.Join(histDir, "workflow.yaml")); rerr != nil {
		t.Errorf("a retry must not erase the history copy: %v", rerr)
	}
}

// R9.S8: a failure at any step of a built-in copy leaves the built-in folder,
// the history and the backups exactly as they were; a retry then works.
func TestCommitFromBuiltinIsAtomic(t *testing.T) {
	for _, step := range []string{stepStage, stepHistory, stepSwap, stepIndex} {
		h := initHome(t)
		inst, err := h.Installed("bug-fix")
		if err != nil || !inst.Builtin {
			t.Fatal(err)
		}
		files := inst.Snapshot.With(workflow.WorkflowFile, workflow.StampVersion(mustFile(t, inst.Snapshot, workflow.WorkflowFile), "9.9.9"))
		c := ports.InstallCommit{
			ID: "bug-fix", Files: files, Version: "9.9.9", PreviousDir: workflow.HistoryDirName(inst.Version, workflow.ContentHash(inst.Snapshot)),
			Index: []workflow.HistoryEntry{entry("9.9.9", "copy"), entry(workflow.HistoryDirName(inst.Version, workflow.ContentHash(inst.Snapshot)), "before")}, FromBuiltin: true,
		}
		before := tree(t, h.WorkflowsDir())
		boom := errors.New("disk full")
		h.faultAt = func(s string) error {
			if s == step {
				return boom
			}
			return nil
		}
		if _, err := h.Commit(c); !errors.Is(err, boom) {
			t.Fatalf("step %s: %v", step, err)
		}
		sameTree(t, before, tree(t, h.WorkflowsDir()))
		h.faultAt = nil
		if _, err := h.Commit(c); err != nil {
			t.Errorf("step %s: retry: %v", step, err)
		}
		if !isCustom(filepath.Join(h.WorkflowsDir(), "bug-fix")) {
			t.Errorf("step %s: not custom after the retry", step)
		}
	}
}

func mustFile(t *testing.T, s workflow.Snapshot, name string) []byte {
	t.Helper()
	b, ok := s.File(name)
	if !ok {
		t.Fatalf("no %s", name)
	}
	return b
}
