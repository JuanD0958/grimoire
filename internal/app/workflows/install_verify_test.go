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

// R3.S1: a lint error leaves an installed workflow, its history and its
// index byte-identical.
func TestInstallLintErrorLeavesInstalledTreeUntouched(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "one"), "")
	install(t, svc, "mine", mkDraft(t, "mine", "v2", "one"), "")
	before := snapshotTree(t, home.WorkflowsDir())
	broken := mkDraft(t, "mine", "v3", "one")
	_ = os.Remove(filepath.Join(broken, "stages/one/stage.yaml"))
	_, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: broken, ID: "mine"})
	var le *workflows.LintError
	if !errors.As(err, &le) {
		t.Fatalf("want LintError, got %v", err)
	}
	after := snapshotTree(t, home.WorkflowsDir())
	if len(after) != len(before) {
		t.Errorf("tree changed: %d vs %d files", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
}

// R4.S4: the marker does not change the workflow hash and is not a stage.
func TestMarkerIsNotAWorkflowInput(t *testing.T) {
	ctx := context.Background()
	svc, home, env, _ := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "one", "two"), "")
	with, err := svc.Resolve(ctx, env, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(installed(home, "mine"), ".custom.json")); err != nil {
		t.Fatal(err)
	}
	without, err := svc.Resolve(ctx, env, "mine")
	if err != nil {
		t.Fatal(err)
	}
	if with.Hash != without.Hash || len(with.Stages) != 2 {
		t.Errorf("hash %s vs %s, stages %d", with.Hash, without.Hash, len(with.Stages))
	}
}

// R2.S3: a draft that names a stage with a traversal path is refused and
// nothing outside the draft or the workflows folder is touched.
func TestInstallRefusesTraversalInStageIDs(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	dir := mkDraft(t, "mine", "x", "one")
	p := filepath.Join(dir, "workflow.yaml")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "stages: [one]", "stages: [one, ../../outside]", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(home.Root, "outside")
	_, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: dir, ID: "mine"})
	if err == nil {
		t.Fatal("traversal in the stage list must be refused")
	}
	if _, statErr := os.Stat(outside); statErr == nil {
		t.Error("nothing outside the workflows folder may be created")
	}
	if _, statErr := os.Stat(installed(home, "mine")); statErr == nil {
		t.Error("nothing may be installed")
	}
}

// R7.S1: the history entry's hash is the content hash of the stored folder.
func TestHistoryEntryHashMatchesStoredContent(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "one"), "")
	install(t, svc, "mine", mkDraft(t, "mine", "v2", "one"), "")
	inst, _ := home.Installed("mine")
	snap, err := home.HistoryVersion("mine", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if got := workflow.ContentHash(snap); got != inst.Index[1].Hash {
		t.Errorf("stored content hash %s, index %s", got, inst.Index[1].Hash)
	}
	if _, ok := snap.File(".custom.json"); ok {
		t.Error("history must not keep the marker")
	}
}
