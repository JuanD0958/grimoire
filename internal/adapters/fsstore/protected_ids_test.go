package fsstore

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// R13.S1: every protected id is synced byte for byte, and edits and extra
// files are undone at the next start.
func TestEveryProtectedIDIsSynced(t *testing.T) {
	h := initHome(t)
	for _, id := range workflow.ProtectedIDs() {
		err := fs.WalkDir(assets.Protected, path.Join("protected", id), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			want, _ := assets.Protected.ReadFile(p)
			got, rerr := os.ReadFile(filepath.Join(h.ProtectedDir(), filepath.FromSlash(p[len("protected/"):])))
			if rerr != nil || string(got) != string(want) {
				t.Errorf("%s: %v / differs", p, rerr)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	rub := filepath.Join(h.ProtectedDir(), "_protocols", "audit-rubric.md")
	extra := filepath.Join(h.ProtectedDir(), workflow.AuditorID, "extra.md")
	if err := os.WriteFile(rub, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extra, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	want, _ := assets.Protected.ReadFile("protected/_protocols/audit-rubric.md")
	if got, _ := os.ReadFile(rub); string(got) != string(want) {
		t.Error("the rubric edit was not undone")
	}
	if _, err := os.Stat(extra); !os.IsNotExist(err) {
		t.Error("the extra file is still there")
	}
}

// R13.S2: listed once, protected source, even with a home folder of that id.
func TestAuditorIsListedOnceAndProtected(t *testing.T) {
	h := initHome(t)
	if err := os.MkdirAll(filepath.Join(h.WorkflowsDir(), workflow.AuditorID), 0o755); err != nil {
		t.Fatal(err)
	}
	ids, err := h.ListGlobalWorkflows()
	if err != nil || countID(ids, workflow.AuditorID) != 1 {
		t.Fatalf("%v %v", ids, err)
	}
	l, err := h.LoadGlobalWorkflow(workflow.AuditorID)
	if err != nil || l.Source != workflow.Protected || len(l.Stages) != 4 {
		t.Fatalf("%+v %v", l, err)
	}
	if len(l.Def.Protocols) != 2 {
		t.Errorf("protocols %v", l.Def.Protocols)
	}
}

// R13.S3: the writers refuse the auditor id and write nothing.
func TestAuditorIDIsRefusedByEveryWriter(t *testing.T) {
	h := initHome(t)
	repo := t.TempDir()
	if p, err := h.ScaffoldOverride(repo, workflow.AuditorID); !errors.Is(err, workflow.ErrProtected) || p != "" {
		t.Errorf("ScaffoldOverride: %q %v", p, err)
	}
	if _, err := h.LoadLocalWorkflow(repo, workflow.AuditorID); !errors.Is(err, workflow.ErrProtected) {
		t.Errorf("LoadLocalWorkflow: %v", err)
	}
	if b, err := h.UpdateBuiltin(workflow.AuditorID); !errors.Is(err, workflow.ErrProtected) || b != "" {
		t.Errorf("UpdateBuiltin: %q %v", b, err)
	}
	if entries, _ := os.ReadDir(repo); len(entries) != 0 {
		t.Errorf("repo was written: %v", entries)
	}
	st, err := h.BuiltinStatus()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range st {
		if s.ID == workflow.AuditorID {
			t.Error("BuiltinStatus lists the auditor")
		}
	}
}
