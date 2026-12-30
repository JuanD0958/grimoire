package workflows_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func listNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// R9.S1, R9.S2, R9.S3, R9.S4: a built-in's edit becomes a custom copy with the same id.
func TestInstallBuiltinCopy(t *testing.T) {
	ctx := context.Background()
	svc, home, env, _ := setup(t)
	svc.WithInstaller(home)
	orig, err := home.Installed("bug-fix")
	if err != nil || !orig.Builtin || orig.Custom {
		t.Fatalf("%+v %v", orig, err)
	}
	origHash := workflow.ContentHash(orig.Snapshot)
	sv, _ := workflow.ParseSemver(orig.Version)

	res, err := svc.InstallBuiltinCopy(ctx, workflows.InstallRequest{ID: "bug-fix", DraftDir: mkDraft(t, "bug-fix", "tuned.", "one"), Note: "edited via workflow-auditor"})
	if err != nil {
		t.Fatal(err)
	}
	want := workflow.Semver{Major: sv.Major, Minor: sv.Minor, Patch: sv.Patch + 1}.String()
	if res.Version != want || res.NoOp { // R9.S2
		t.Fatalf("version %s, want %s (%+v)", res.Version, want, res)
	}
	inst, _ := home.Installed("bug-fix")
	if !inst.Custom || inst.Builtin || len(inst.Index) != 2 { // R9.S1
		t.Fatalf("after: %+v", inst)
	}
	dir := filepath.Join(home.WorkflowsDir(), "bug-fix")
	if _, err := os.Stat(filepath.Join(dir, ".builtin.json")); !os.IsNotExist(err) {
		t.Error("the manifest was carried over")
	}
	hist, err := home.HistoryVersion("bug-fix", inst.Index[1].Version)
	if err != nil || workflow.ContentHash(hist) != origHash {
		t.Errorf("the history does not hold the original: %v", err)
	}
	for _, f := range hist.Files {
		if f.Path == ".builtin.json" {
			t.Error("the history holds the manifest")
		}
	}
	backups := listNames(t, filepath.Join(home.WorkflowsDir(), ".backup"))
	if len(backups) != 1 || !strings.HasPrefix(backups[0], "bug-fix-") {
		t.Fatalf("backups %v", backups)
	}
	if _, err := os.Stat(filepath.Join(home.WorkflowsDir(), ".backup", backups[0], ".builtin.json")); err != nil {
		t.Errorf("the backup is not a full copy: %v", err)
	}
	// R9.S3: the clash is reported and built-in updates skip it.
	list, _ := svc.List(ctx, env)
	for _, s := range list {
		if s.ID == "bug-fix" && (!s.Custom || !s.BuiltinClash) {
			t.Errorf("row %+v", s)
		}
	}
	if _, err := home.UpdateBuiltin("bug-fix"); err == nil {
		t.Error("U replaced the custom copy")
	}
	if st, _ := home.BuiltinStatus(); func() bool {
		for _, s := range st {
			if s.ID == "bug-fix" {
				return true
			}
		}
		return false
	}() {
		t.Error("BuiltinStatus lists the copy")
	}
	// R9.S4: edit through the normal path, then restore the original.
	if _, err := svc.Install(ctx, workflows.InstallRequest{ID: "bug-fix", DraftDir: mkDraft(t, "bug-fix", "tuned again.", "one")}); err != nil {
		t.Fatalf("edit: %v", err)
	}
	inst, _ = home.Installed("bug-fix")
	var origDir string
	for _, e := range inst.Index {
		if e.Hash == origHash {
			origDir = e.Version
		}
	}
	if origDir == "" {
		t.Fatalf("the original is not in the history: %+v", inst.Index)
	}
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "bug-fix", Version: origDir}); err != nil {
		t.Errorf("restore: %v", err)
	}
}

// R9.S5, R9.S6, R9.S7, R9.S9: refusals.
func TestInstallBuiltinCopyRefusals(t *testing.T) {
	ctx := context.Background()
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	draft := func(id string) workflows.InstallRequest {
		return workflows.InstallRequest{ID: id, DraftDir: mkDraft(t, id, "x.", "one")}
	}
	// S7: the normal paths still refuse a built-in id.
	if _, err := svc.Install(ctx, draft("bug-fix")); err == nil {
		t.Error("Install accepted a built-in id")
	}
	// S6: not a built-in of this release / folder missing.
	if err := os.MkdirAll(filepath.Join(home.WorkflowsDir(), "mine"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallBuiltinCopy(ctx, draft("mine")); !errors.Is(err, workflows.ErrNotBuiltin) {
		t.Errorf("not a built-in: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(home.WorkflowsDir(), "ticket-triage")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallBuiltinCopy(ctx, draft("ticket-triage")); !errors.Is(err, workflows.ErrNotBuiltin) {
		t.Errorf("folder missing: %v", err)
	}
	// S9: protected.
	if _, err := svc.InstallBuiltinCopy(ctx, draft(workflow.AuditorID)); !errors.Is(err, workflow.ErrProtected) {
		t.Errorf("protected: %v", err)
	}
	// S5: once custom, the copy path refuses.
	if _, err := svc.InstallBuiltinCopy(ctx, draft("bug-fix")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallBuiltinCopy(ctx, draft("bug-fix")); !errors.Is(err, workflows.ErrAlreadyCustom) {
		t.Errorf("already custom: %v", err)
	}
}
