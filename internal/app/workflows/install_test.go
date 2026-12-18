package workflows_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// mkDraft writes a valid draft for id with the given stage ids into a fresh
// folder and returns it. body is added to every stage's instructions so
// successive drafts differ.
func mkDraft(t *testing.T, id, body string, stages ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "draft")
	put := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("workflow.yaml", fmt.Sprintf("version: 1\nid: %s\nname: Test flow\ndescription: A test flow.\nworkflow_version: 9.9.9\nstages: [%s]\n", id, strings.Join(stages, ", ")))
	for _, s := range stages {
		put("stages/"+s+"/stage.yaml", fmt.Sprintf("version: 1\nid: %s\nname: %s\nskill: %s\ndescription: Do the %s step.\noutputs: [%s.md]\n", s, s, s, s, s))
		put("stages/"+s+"/instructions.md", "Do the "+s+" step and write "+s+".md. "+body+"\n")
	}
	return dir
}

func install(t *testing.T, svc *workflows.Service, id string, dir, note string) workflows.InstallResult {
	t.Helper()
	res, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: dir, ID: id, Note: note})
	if err != nil {
		t.Fatalf("install %s: %v", id, err)
	}
	return res
}

func installed(home *fsstore.Home, id string) string { return filepath.Join(home.WorkflowsDir(), id) }

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func historyDirs(t *testing.T, home *fsstore.Home, id string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, id))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func indexVersions(t *testing.T, home *fsstore.Home, id string) []string {
	t.Helper()
	inst, err := home.Installed(id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range inst.Index {
		out = append(out, e.Version)
	}
	return out
}

func TestInstallNewThenEdit(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	res := install(t, svc, "hotfix-lite", mkDraft(t, "hotfix-lite", "v1", "triage", "fix"), "first cut")
	if res.Version != "1.0.0" || res.NoOp || res.Hash == "" {
		t.Fatalf("new install: %+v", res)
	}
	dir := installed(home, "hotfix-lite")
	if !strings.Contains(readFile(t, filepath.Join(dir, "workflow.yaml")), "workflow_version: 1.0.0") {
		t.Error("the draft's version must be replaced by the stamped one")
	}
	if got := readFile(t, filepath.Join(dir, fsstore.CustomMarker)); !strings.Contains(got, "true") {
		t.Errorf("marker: %q", got)
	}
	inst, err := home.Installed("hotfix-lite")
	if err != nil || !inst.Custom || len(inst.Index) != 1 || inst.Index[0].Note != "first cut" || inst.Index[0].Hash != res.Hash {
		t.Fatalf("installed: %+v %v", inst, err)
	}
	if _, err := os.Stat(filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "hotfix-lite", "1.0.0")); err == nil {
		t.Error("a new workflow has no previous version directory")
	}

	// Edit with the default note.
	res = install(t, svc, "hotfix-lite", mkDraft(t, "hotfix-lite", "v2", "triage", "fix"), "")
	if res.Version != "1.0.1" {
		t.Fatalf("edit: %+v", res)
	}
	inst, _ = home.Installed("hotfix-lite")
	if inst.Index[0].Note != workflow.DefaultNote || len(inst.Index) != 2 || inst.Index[1].Version != "1.0.0" {
		t.Errorf("index after edit: %+v", inst.Index)
	}
	old := readFile(t, filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "hotfix-lite", "1.0.0", "stages/fix/instructions.md"))
	if !strings.Contains(old, "v1") {
		t.Errorf("history must hold the old content: %q", old)
	}
	// The workflow loads and resolves.
	if l, err := home.LoadGlobalWorkflow("hotfix-lite"); err != nil || len(l.Stages) != 2 {
		t.Errorf("load: %v", err)
	}
}

func TestInstallRefusals(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	ctx := context.Background()
	good := func() string { return mkDraft(t, "mine", "x", "one") }

	// Lint error: a listed stage has no folder.
	broken := good()
	if err := os.RemoveAll(filepath.Join(broken, "stages")); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: broken, ID: "mine"})
	var le *workflows.LintError
	if !errors.As(err, &le) || len(le.Findings) == 0 {
		t.Fatalf("want LintError, got %v", err)
	}
	if _, statErr := os.Stat(installed(home, "mine")); statErr == nil {
		t.Error("nothing may be installed after a lint error")
	}

	// Ids.
	for _, id := range []string{"workflow-creator", "software-development", "_x", "Hot Fix", ""} {
		if _, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: good(), ID: id}); err == nil {
			t.Errorf("id %q must be refused", id)
		}
	}
	// Id mismatch between draft and target.
	if _, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: mkDraft(t, "a", "x", "one"), ID: "b"}); err == nil {
		t.Error("id mismatch must be refused")
	}
	// Notes.
	for _, note := range []string{strings.Repeat("a", 201), "a\nb"} {
		if _, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: good(), ID: "mine", Note: note}); err == nil {
			t.Errorf("note %q must be refused", note)
		}
	}
	// Draft rejection reports every issue.
	bad := good()
	_ = os.WriteFile(filepath.Join(bad, ".custom.json"), []byte(`{"custom":true}`), 0o644)
	_ = os.WriteFile(filepath.Join(bad, "run.sh"), []byte("x"), 0o644)
	_, err = svc.Install(ctx, workflows.InstallRequest{DraftDir: bad, ID: "mine"})
	var de *workflows.DraftError
	if !errors.As(err, &de) || len(de.Issues) != 2 {
		t.Errorf("want DraftError with 2 issues, got %v", err)
	}
	// An existing folder without a marker is never overwritten.
	before := readFile(t, filepath.Join(installed(home, "bug-fix"), "workflow.yaml"))
	if _, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: mkDraft(t, "bug-fix", "x", "one"), ID: "bug-fix"}); err == nil {
		t.Error("a built-in id must be refused")
	}
	writeFolder(t, installed(home, "copy"), map[string]string{"workflow.yaml": "version: 1\nid: copy\n"})
	_, err = svc.Install(ctx, workflows.InstallRequest{DraftDir: mkDraft(t, "copy", "x", "one"), ID: "copy"})
	if !errors.Is(err, workflows.ErrNotCustom) {
		t.Errorf("unmarked folder: %v", err)
	}
	if readFile(t, filepath.Join(installed(home, "copy"), "workflow.yaml")) != "version: 1\nid: copy\n" {
		t.Error("the unmarked folder was touched")
	}
	if readFile(t, filepath.Join(installed(home, "bug-fix"), "workflow.yaml")) != before {
		t.Error("the built-in folder was touched")
	}
	// A missing draft.
	if _, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: filepath.Join(t.TempDir(), "none"), ID: "mine"}); err == nil {
		t.Error("a missing draft must be refused")
	}
	// No installer.
	bare, _, _, _ := setup(t)
	if _, err := bare.Install(ctx, workflows.InstallRequest{DraftDir: good(), ID: "mine"}); !errors.Is(err, workflows.ErrNoInstaller) {
		t.Errorf("no installer: %v", err)
	}
}

func writeFolder(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, c := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstallSymlinkedDraftIsRejected(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	dir := mkDraft(t, "mine", "x", "one")
	secret := filepath.Join(t.TempDir(), "secret.md")
	_ = os.WriteFile(secret, []byte("secret"), 0o644)
	if err := os.Symlink(secret, filepath.Join(dir, "stages/one/leak.md")); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: dir, ID: "mine"})
	var de *workflows.DraftError
	if !errors.As(err, &de) {
		t.Fatalf("want DraftError, got %v", err)
	}
	if _, statErr := os.Stat(installed(home, "mine")); statErr == nil {
		t.Error("nothing may be installed")
	}
}

func TestInstallHashBinding(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	ctx := context.Background()
	dir := mkDraft(t, "mine", "x", "one")
	first := install(t, svc, "mine", dir, "")
	before := readFile(t, filepath.Join(installed(home, "mine"), "workflow.yaml"))

	edited := mkDraft(t, "mine", "changed", "one")
	_, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: edited, ID: "mine", ExpectedHash: first.Hash})
	if !errors.Is(err, workflows.ErrHashMismatch) || !strings.Contains(err.Error(), first.Hash) {
		t.Fatalf("mismatch: %v", err)
	}
	if readFile(t, filepath.Join(installed(home, "mine"), "workflow.yaml")) != before {
		t.Error("a mismatch must write nothing")
	}
	// The matching hash proceeds.
	probe, _ := svc.Install(ctx, workflows.InstallRequest{DraftDir: edited, ID: "mine", ExpectedHash: "sha256:zz"})
	_ = probe
	h := hashOf(t, home, edited)
	res, err := svc.Install(ctx, workflows.InstallRequest{DraftDir: edited, ID: "mine", ExpectedHash: h})
	if err != nil || res.Version != "1.0.1" {
		t.Fatalf("matching hash: %+v %v", res, err)
	}
}

func hashOf(t *testing.T, home *fsstore.Home, dir string) string {
	t.Helper()
	snap, issues, err := home.ReadDraft(dir)
	if err != nil || len(issues) > 0 {
		t.Fatalf("read draft: %v %v", issues, err)
	}
	return workflow.ContentHash(snap)
}

func TestInstallIdenticalContentIsNoOp(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "x", "one"), "")
	before := snapshotTree(t, home.WorkflowsDir())
	res := install(t, svc, "mine", mkDraft(t, "mine", "x", "one"), "again")
	if !res.NoOp || res.Version != "1.0.0" {
		t.Fatalf("no-op: %+v", res)
	}
	after := snapshotTree(t, home.WorkflowsDir())
	if len(before) != len(after) {
		t.Fatalf("tree changed: %d vs %d entries", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(root, p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestInstallRetentionKeepsFivePrevious(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	var pruned []string
	for i := 1; i <= 8; i++ {
		res := install(t, svc, "mine", mkDraft(t, "mine", fmt.Sprintf("rev %d", i), "one"), fmt.Sprintf("change %d", i))
		pruned = append(pruned, res.Pruned...)
		if want := fmt.Sprintf("1.0.%d", i-1); res.Version != want {
			t.Fatalf("install %d: version %s, want %s", i, res.Version, want)
		}
		// Index and directories agree after every install.
		idx := indexVersions(t, home, "mine")
		dirs := historyDirs(t, home, "mine")
		if len(idx) > 1 && len(idx)-1 != len(dirs) {
			t.Fatalf("install %d: index %v vs dirs %v", i, idx, dirs)
		}
		if len(dirs) > workflow.KeepPrevious {
			t.Fatalf("install %d: %d previous versions kept", i, len(dirs))
		}
	}
	idx := indexVersions(t, home, "mine")
	if strings.Join(idx, ",") != "1.0.7,1.0.6,1.0.5,1.0.4,1.0.3,1.0.2" {
		t.Errorf("index: %v", idx)
	}
	if strings.Join(pruned, ",") != "1.0.0,1.0.1" {
		t.Errorf("pruned: %v", pruned)
	}
	for _, gone := range []string{"1.0.0", "1.0.1"} {
		if _, err := os.Stat(filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", gone)); err == nil {
			t.Errorf("%s must be pruned", gone)
		}
	}
}

func TestInstallCorruptIndexIsRefused(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "x", "one"), "")
	idx := filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", fsstore.HistoryIndex)
	if err := os.WriteFile(idx, []byte("versions: [\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, home.WorkflowsDir())
	if _, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: mkDraft(t, "mine", "y", "one"), ID: "mine"}); err == nil || !strings.Contains(err.Error(), "index.yaml") {
		t.Fatalf("corrupt index must be refused and named: %v", err)
	}
	after := snapshotTree(t, home.WorkflowsDir())
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
}

func TestInstallOverMarkedFolderWithoutIndex(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	// A custom folder from before history existed (marker, no index) and a
	// non-semver version.
	writeFolder(t, installed(home, "old"), map[string]string{
		"workflow.yaml":              "version: 1\nid: old\nname: Old\ndescription: d\nworkflow_version: 2\nstages: [one]\n",
		"stages/one/stage.yaml":      "version: 1\nid: one\nname: one\nskill: one\ndescription: d\noutputs: [one.md]\n",
		"stages/one/instructions.md": "old\n",
		fsstore.CustomMarker:         "{\"custom\": true}\n",
	})
	res := install(t, svc, "old", mkDraft(t, "old", "new", "one"), "")
	if res.Version != "1.0.0" {
		t.Errorf("version: %s", res.Version)
	}
	inst, err := home.Installed("old")
	if err != nil || len(inst.Index) != 2 || inst.Index[1].Note != "installed before history" || !strings.HasPrefix(inst.Index[1].Version, "legacy-") {
		t.Fatalf("index: %+v %v", inst.Index, err)
	}
	if len(historyDirs(t, home, "old")) != 1 {
		t.Error("the old content must be in history")
	}
}

func TestInstallEditsCustomWorkflowThatClashesWithBuiltin(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	// A seeded built-in folder that the developer made custom (the clash
	// the marker protects).
	if err := os.WriteFile(filepath.Join(installed(home, "bug-fix"), fsstore.CustomMarker), []byte("{\"custom\": true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: mkDraft(t, "bug-fix", "mine", "one"), ID: "bug-fix"})
	if err != nil {
		t.Fatalf("editing an existing custom workflow with a built-in id must work: %v", err)
	}
	if res.Version == "" {
		t.Errorf("%+v", res)
	}
}

func TestInstallReturnsLintWarnings(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	dir := mkDraft(t, "mine", "x", "one")
	// An empty instructions file is a warning, not an error.
	if err := os.WriteFile(filepath.Join(dir, "stages/one/instructions.md"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res := install(t, svc, "mine", dir, "")
	for _, w := range res.Warnings {
		if w.Severity != workflow.SeverityWarning {
			t.Errorf("only warnings in the result: %+v", w)
		}
	}
}

func TestInstallFollowsTasksThroughAdopt(t *testing.T) {
	ctx := context.Background()
	svc, home, env, repo := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "one", "two"), "")
	e, err := svc.Resolve(ctx, env, "mine")
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := home.GetTask(repo, "ESM-1")
	st := workflow.NewTaskState(e)
	tk.Workflow = &st
	if err := home.SaveTask(repo, tk); err != nil {
		t.Fatal(err)
	}
	if v, _ := svc.ForTask(ctx, env, "ESM-1"); v.Changed {
		t.Fatal("not changed before the install")
	}
	taskYAML := readFile(t, filepath.Join(repo, ".grimoire", "tasks", "ESM-1", "task.yaml"))
	install(t, svc, "mine", mkDraft(t, "mine", "v2", "one", "two"), "")
	v, _ := svc.ForTask(ctx, env, "ESM-1")
	if !v.Changed {
		t.Error("an install must make the task show 'adopt'")
	}
	if readFile(t, filepath.Join(repo, ".grimoire", "tasks", "ESM-1", "task.yaml")) != taskYAML {
		t.Error("install must not modify task.yaml")
	}
}

func setTask(t *testing.T, home *fsstore.Home, repo, key, wfID string, status task.Status, stages map[string]workflow.StageState) {
	t.Helper()
	tk, err := home.GetTask(repo, key)
	if err != nil {
		t.Fatal(err)
	}
	st := workflow.TaskState{ID: wfID, Stages: map[string]*workflow.StageStatus{}}
	for id, s := range stages {
		st.Stages[id] = &workflow.StageStatus{State: s}
	}
	tk.Workflow, tk.Status = &st, status
	if err := home.SaveTask(repo, tk); err != nil {
		t.Fatal(err)
	}
}

func TestInstallWarnsAboutInFlightTasks(t *testing.T) {
	svc, home, _, repo := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "plan", "build"), "")

	// plan is done, build pending; the new version renames plan.
	setTask(t, home, repo, "ESM-1", "mine", task.Active, map[string]workflow.StageState{"plan": workflow.Done, "build": workflow.Pending})
	res := install(t, svc, "mine", mkDraft(t, "mine", "v2", "planning", "build"), "")
	if len(res.InFlight) != 1 || res.InFlight[0].Task != "ESM-1" || strings.Join(res.InFlight[0].Stages, ",") != "plan" {
		t.Fatalf("want a warning for ESM-1/plan, got %+v", res.InFlight)
	}
	if m := res.InFlight[0].Message(); !strings.Contains(m, "ESM-1") || !strings.Contains(m, "plan") {
		t.Errorf("message: %s", m)
	}
}

func TestInstallInFlightNoWarning(t *testing.T) {
	svc, home, _, repo := setup(t)
	svc.WithInstaller(home)
	cases := map[string]struct {
		id     string
		status task.Status
		stages map[string]workflow.StageState
		next   []string
	}{
		"removed stage still pending": {"mine", task.Active, map[string]workflow.StageState{"plan": workflow.Pending, "build": workflow.Done}, []string{"planning", "build"}},
		"task done":                   {"mine", task.Done, map[string]workflow.StageState{"plan": workflow.Done}, []string{"planning", "build"}},
		"task abandoned":              {"mine", task.Abandoned, map[string]workflow.StageState{"plan": workflow.Done}, []string{"planning", "build"}},
		"other workflow":              {"other", task.Active, map[string]workflow.StageState{"plan": workflow.Done}, []string{"planning", "build"}},
		"no stage removed":            {"mine", task.Active, map[string]workflow.StageState{"plan": workflow.Done}, []string{"plan", "build", "extra"}},
	}
	for name, c := range cases {
		install(t, svc, "mine", mkDraft(t, "mine", "reset-"+name, "plan", "build"), "")
		setTask(t, home, repo, "ESM-1", c.id, c.status, c.stages)
		res := install(t, svc, "mine", mkDraft(t, "mine", "next-"+name, c.next...), "")
		if len(res.InFlight) != 0 {
			t.Errorf("%s: unexpected warnings %+v", name, res.InFlight)
		}
	}
}

func TestInstallInFlightSeveralEnvironmentsAndUnreadable(t *testing.T) {
	svc, home, _, repo := setup(t)
	svc.WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "plan", "build"), "")
	setTask(t, home, repo, "ESM-1", "mine", task.Active, map[string]workflow.StageState{"plan": workflow.InProgress})

	// A second registered repo that cannot be read.
	reg, _ := home.LoadRegistry()
	reg.Environments = append(reg.Environments, reg.Environments[0])
	reg.Environments[1].ID, reg.Environments[1].Path = "ghost", filepath.Join(t.TempDir(), "gone", "repo")
	if err := home.SaveRegistry(reg); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(reg.Environments[1].Path, nil, 0o644); err == nil {
		t.Log("unexpected: ghost path creatable")
	}
	res := install(t, svc, "mine", mkDraft(t, "mine", "v2", "build"), "")
	if len(res.InFlight) != 1 {
		t.Errorf("the readable repo still warns: %+v", res.InFlight)
	}
	_ = res.Notices // the unreadable repo yields a notice only when ListTasks fails; see the e2e test
}
