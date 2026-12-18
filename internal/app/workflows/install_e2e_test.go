package workflows_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// TestInstallRestoreLifecycle walks one workflow through a long life: seven
// installs (so the oldest versions are pruned), a restore, a second restore
// of a version that was just pruned, and checks the folders, the index and
// the loaded workflow after every step.
func TestInstallRestoreLifecycle(t *testing.T) {
	ctx := context.Background()
	svc, home, env, _ := setup(t)
	svc.WithInstaller(home)
	check := func(step string) {
		t.Helper()
		inst, err := home.Installed("life")
		if err != nil || !inst.Custom {
			t.Fatalf("%s: %+v %v", step, inst, err)
		}
		dirs := historyDirs(t, home, "life")
		if len(inst.Index)-1 != len(dirs) {
			t.Fatalf("%s: index %v vs directories %v", step, indexVersions(t, home, "life"), dirs)
		}
		for _, d := range dirs {
			found := false
			for _, e := range inst.Index[1:] {
				found = found || e.Version == d
			}
			if !found {
				t.Fatalf("%s: directory %s has no index entry", step, d)
			}
		}
		if len(dirs) > workflow.KeepPrevious {
			t.Fatalf("%s: %d previous versions", step, len(dirs))
		}
		if _, err := svc.Resolve(ctx, env, "life"); err != nil {
			t.Fatalf("%s: the workflow must resolve: %v", step, err)
		}
		if _, err := os.Stat(filepath.Join(home.WorkflowsDir(), fsstore.StagingDir)); err == nil {
			t.Fatalf("%s: staging left behind", step)
		}
	}
	for i := 0; i < 7; i++ {
		install(t, svc, "life", mkDraft(t, "life", fmt.Sprintf("rev %d", i), "one"), "")
		check(fmt.Sprintf("install %d", i))
	}
	res, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "life", Version: "1.0.3"})
	if err != nil || res.Version != "1.0.7" {
		t.Fatalf("restore: %+v %v", res, err)
	}
	check("restore")
	if got := readFile(t, filepath.Join(installed(home, "life"), "stages/one/instructions.md")); !strings.Contains(got, "rev 3") {
		t.Errorf("restored content: %q", got)
	}
	// 1.0.0 and 1.0.1 were pruned long ago.
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "life", Version: "1.0.0"}); err == nil {
		t.Error("a pruned version cannot be restored")
	}
	check("after the refused restore")
}
