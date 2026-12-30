package workflows_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// R13.S2, R13.S5: one protected row for the auditor, not custom, no error.
func TestAuditorRowIsProtected(t *testing.T) {
	svc, _, env, _ := setup(t)
	list, err := svc.List(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range list {
		if s.ID == workflow.AuditorID {
			n++
			if s.Source != workflow.Protected || s.Custom || s.Err != nil || s.Overridden {
				t.Errorf("%+v", s)
			}
			if ok, _ := s.Editable(); ok {
				t.Error("the auditor is editable")
			}
		}
	}
	if n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// R13.S3: extends, Install and Restore refuse the auditor id.
func TestAuditorIDIsRefusedByServiceWriters(t *testing.T) {
	ctx := context.Background()
	svc, _, env, repo := setup(t)
	dir := filepath.Join(repo, ".grimoire", "workflows", "my-flow")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	def := "version: 1\nid: my-flow\nextends: global:workflow-auditor\noverrides:\n  stages: {}\n  add_stages: []\n  remove_stages: []\n"
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(ctx, env, "my-flow"); !errors.Is(err, workflow.ErrProtected) {
		t.Errorf("extends: %v", err)
	}
	if _, err := svc.ScaffoldOverride(ctx, env, workflow.AuditorID); !errors.Is(err, workflow.ErrProtected) {
		t.Errorf("ScaffoldOverride: %v", err)
	}
	if _, err := svc.Install(ctx, workflows.InstallRequest{ID: workflow.AuditorID, DraftDir: t.TempDir()}); err == nil {
		t.Error("Install accepted the auditor id")
	}
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: workflow.AuditorID, Version: "1.0.0"}); err == nil {
		t.Error("Restore accepted the auditor id")
	}
}
