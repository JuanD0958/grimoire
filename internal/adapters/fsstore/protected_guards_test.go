package fsstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// snapshotTree maps every file under dir (relative path) to its content, and
// every folder to "" so empty folders count too.
func snapshotTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		b, rerr := os.ReadFile(p)
		out[rel] = string(b)
		return rerr
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestScaffoldOverrideRefusesProtected(t *testing.T) { // R5.S1
	h := initHome(t)
	repo := t.TempDir()
	p, err := h.ScaffoldOverride(repo, workflow.CreatorID)
	if !errors.Is(err, workflow.ErrProtected) || p != "" {
		t.Fatalf("%q %v", p, err)
	}
	if entries, _ := os.ReadDir(repo); len(entries) != 0 {
		t.Errorf("repo was written: %v", entries)
	}
}

func TestLoadLocalWorkflowRefusesProtected(t *testing.T) { // R5.S2
	h := initHome(t)
	repo := t.TempDir()
	// Even a valid folder with that id in the repo is refused, not loaded.
	dir := filepath.Join(localWorkflowsDir(repo), workflow.CreatorID)
	if err := os.MkdirAll(filepath.Join(dir, "stages", "one"), 0o755); err != nil {
		t.Fatal(err)
	}
	def := "version: 1\nid: workflow-creator\nname: Mine\ndescription: x\nworkflow_version: 1.0.0\nstages: [one]\nprotocols: []\nrequires_capabilities: []\n"
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := h.LoadLocalWorkflow(repo, workflow.CreatorID)
	if !errors.Is(err, workflow.ErrProtected) || l != nil {
		t.Fatalf("%v %v", l, err)
	}
	if _, err := h.LoadLocalWorkflow(repo, "other"); errors.Is(err, workflow.ErrProtected) {
		t.Error("other ids must not get the protected error")
	}
}

func TestScaffoldOverrideOtherIDsUnchanged(t *testing.T) { // R5.S4 (adapter)
	h := initHome(t)
	p, err := h.ScaffoldOverride(t.TempDir(), "software-development")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Error(err)
	}
}

func TestBuiltinStatusOmitsProtected(t *testing.T) { // R6.S1, R6.S4
	h := initHome(t)
	before := states(t, h)
	if _, ok := before[workflow.CreatorID]; ok {
		t.Fatal("protected workflow in the status list")
	}
	if len(before) == 0 {
		t.Fatal("no built-ins reported")
	}
	// A home folder with the id (even a perfect copy of the embed) still isn't reported.
	dir := filepath.Join(h.WorkflowsDir(), workflow.CreatorID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	after := states(t, h)
	if _, ok := after[workflow.CreatorID]; ok {
		t.Error("home folder made the protected workflow appear")
	}
	if !reflect.DeepEqual(before, after) {
		t.Errorf("other built-ins changed:\n%v\n%v", before, after)
	}
}

func TestUpdateBuiltinRefusesProtected(t *testing.T) { // R6.S2
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), workflow.CreatorID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mine.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	homeBefore, rtBefore := snapshotTree(t, h.WorkflowsDir()), snapshotTree(t, h.ProtectedDir())
	backup, err := h.UpdateBuiltin(workflow.CreatorID)
	if !errors.Is(err, workflow.ErrProtected) || backup != "" {
		t.Fatalf("%q %v", backup, err)
	}
	if !reflect.DeepEqual(homeBefore, snapshotTree(t, h.WorkflowsDir())) {
		t.Error("home workflows changed (a .backup would show here)")
	}
	if !reflect.DeepEqual(rtBefore, snapshotTree(t, h.ProtectedDir())) {
		t.Error("runtime copy changed")
	}
}

func TestProtectedIsNeverCustom(t *testing.T) { // R6.S3 (adapter)
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), workflow.CreatorID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mark(t, dir, `{"custom": true}`)
	cws, err := h.CustomWorkflows()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cws {
		if c.ID == workflow.CreatorID {
			t.Errorf("reported as custom: %+v", c)
		}
	}
}

func TestSeedingNeverWritesProtected(t *testing.T) { // R11.S4, R11.S5
	h := initHome(t)
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), workflow.CreatorID)); !os.IsNotExist(err) {
		t.Fatalf("fresh home: %v", err)
	}
	// A home created before this release: built-ins already seeded, user edits and a custom folder.
	custom := filepath.Join(h.WorkflowsDir(), "hotfix")
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	mark(t, custom, `{"custom": true}`)
	edit := filepath.Join(h.WorkflowsDir(), "bug-fix", "workflow.yaml")
	if err := os.WriteFile(edit, []byte("# mine\n"+mustRead(t, edit)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(h.ProtectedDir()); err != nil { // never written before this release
		t.Fatal(err)
	}
	before := snapshotTree(t, h.WorkflowsDir())
	statusBefore := states(t, h)
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, snapshotTree(t, h.WorkflowsDir())) {
		t.Error("starting changed ~/.grimoire/workflows")
	}
	if !reflect.DeepEqual(statusBefore, states(t, h)) {
		t.Error("BuiltinStatus changed")
	}
	if _, err := os.Stat(filepath.Join(h.WorkflowsDir(), workflow.CreatorID)); !os.IsNotExist(err) {
		t.Errorf("creator folder appeared in the home: %v", err)
	}
}
