package workflows_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// noEnv is an environment with no repository behind it, enough to resolve
// global workflows.
var noEnv = environment.Environment{ID: "none", Path: "/nonexistent/repo"}

// setupHome builds a service on a bare home (an empty workflows folder, no
// seeded built-ins, no repository), which is much faster than setup.
func setupHome(t *testing.T) (*workflows.Service, *fsstore.Home) {
	t.Helper()
	home, err := fsstore.NewHome(filepath.Join(apptest.TempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(home.WorkflowsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	return workflows.New(home, home, home, "juan", func() time.Time { return now }).WithInstaller(home), home
}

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
	svc, home := setupHome(t)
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
	svc, home := setupHome(t)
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
	svc, home := setupHome(t)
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
	svc, home := setupHome(t)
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
	svc, home := setupHome(t)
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
	svc, home := setupHome(t)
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
	svc, home := setupHome(t)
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
	svc, _ := setupHome(t)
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

// fakeTasks serves canned tasks per repository, and fails for one.
type fakeTasks struct {
	*fsstore.Home
	byRepo map[string][]task.Task
	fail   string
}

func (f fakeTasks) ListTasks(repo string) ([]task.Task, error) {
	if repo == f.fail {
		return nil, errors.New("disk on fire")
	}
	return f.byRepo[repo], nil
}

func TestInstallInFlightSeveralEnvironmentsAndUnreadable(t *testing.T) {
	_, home, env, _ := setup(t)
	mk := func(key string) task.Task {
		return task.Task{Key: key, Status: task.Active, Workflow: &workflow.TaskState{ID: "mine",
			Stages: map[string]*workflow.StageStatus{"plan": {State: workflow.Done}}}}
	}
	reg, _ := home.LoadRegistry()
	e2, e3 := env, env
	e2.ID, e2.Path = "two", "/repos/two"
	e3.ID, e3.Path = "three", "/repos/three"
	reg.Environments = []environment.Environment{e2, env, e3}
	if err := home.SaveRegistry(reg); err != nil {
		t.Fatal(err)
	}
	ft := fakeTasks{Home: home, fail: "/repos/three", byRepo: map[string][]task.Task{
		env.Path:     {mk("ESM-2"), mk("ESM-1")},
		"/repos/two": {mk("TWO-1")},
	}}
	svc := workflows.New(home, home, ft, "u", nil).WithInstaller(home)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "plan", "build"), "")
	res := install(t, svc, "mine", mkDraft(t, "mine", "v2", "build"), "")
	var got []string
	for _, w := range res.InFlight {
		got = append(got, w.Env+":"+w.Task)
	}
	// Registry order, then task key within a repository.
	want := "/repos/two:TWO-1," + env.Path + ":ESM-1," + env.Path + ":ESM-2"
	if strings.Join(got, ",") != want {
		t.Errorf("warnings %v, want %s", got, want)
	}
	if len(res.Notices) != 1 || !strings.Contains(res.Notices[0], "/repos/three") || !strings.Contains(res.Notices[0], "incomplete") {
		t.Errorf("an unreadable repo must give a notice, not an error: %v", res.Notices)
	}
}

// restoreFixture installs versions 1.0.0 to 1.0.3 of "mine"; each revision
// has a distinct stage-one instruction.
func restoreFixture(t *testing.T) (*workflows.Service, *fsstore.Home) {
	t.Helper()
	svc, home := setupHome(t)
	for i := 0; i < 4; i++ {
		install(t, svc, "mine", mkDraft(t, "mine", fmt.Sprintf("rev %d", i), "one"), fmt.Sprintf("note %d", i))
	}
	return svc, home
}

func TestRestoreInstallsOldContentAsNewVersion(t *testing.T) {
	svc, home := restoreFixture(t)
	res, err := svc.Restore(context.Background(), workflows.RestoreRequest{ID: "mine", Version: "1.0.1"})
	if err != nil || res.Version != "1.0.4" || res.NoOp {
		t.Fatalf("restore: %+v %v", res, err)
	}
	if got := readFile(t, filepath.Join(installed(home, "mine"), "stages/one/instructions.md")); !strings.Contains(got, "rev 1") {
		t.Errorf("restored content: %q", got)
	}
	if !strings.Contains(readFile(t, filepath.Join(installed(home, "mine"), "workflow.yaml")), "workflow_version: 1.0.4") {
		t.Error("restore must stamp a new version")
	}
	inst, _ := home.Installed("mine")
	if inst.Index[0].Version != "1.0.4" || inst.Index[0].Note != "restored from 1.0.1" || inst.Index[1].Version != "1.0.3" {
		t.Errorf("index: %+v", inst.Index)
	}
	// History is never rewritten: 1.0.1 is still there.
	if v := indexVersions(t, home, "mine"); !contains(v, "1.0.1") {
		t.Errorf("1.0.1 must stay in the history: %v", v)
	}
	if _, err := os.Stat(filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", "1.0.1", "workflow.yaml")); err != nil {
		t.Errorf("1.0.1 directory must stay: %v", err)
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

func TestRestoreRefusals(t *testing.T) {
	svc, home := restoreFixture(t)
	ctx := context.Background()
	before := snapshotTree(t, home.WorkflowsDir())
	same := func(what string) {
		t.Helper()
		after := snapshotTree(t, home.WorkflowsDir())
		if len(after) != len(before) {
			t.Errorf("%s: tree changed", what)
		}
		for k, v := range before {
			if after[k] != v {
				t.Errorf("%s: %s changed", what, k)
			}
		}
	}
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "mine", Version: "9.9.9"}); !errors.Is(err, workflows.ErrUnknownVersion) {
		t.Errorf("unknown version: %v", err)
	}
	same("unknown version")
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "nothing", Version: "1.0.0"}); err == nil {
		t.Error("a workflow that is not installed cannot be restored")
	}
	writeFolder(t, installed(home, "copy"), map[string]string{"workflow.yaml": "version: 1\nid: copy\n"})
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "copy", Version: "1.0.0"}); !errors.Is(err, workflows.ErrNotCustom) {
		t.Errorf("built-in: %v", err)
	}
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "workflow-creator", Version: "1.0.0"}); err == nil {
		t.Error("reserved id")
	}
	// The directory of a listed version is gone.
	if err := os.RemoveAll(filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", "1.0.0")); err != nil {
		t.Fatal(err)
	}
	before = snapshotTree(t, home.WorkflowsDir())
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "mine", Version: "1.0.0"}); !errors.Is(err, workflows.ErrUnknownVersion) {
		t.Errorf("missing directory: %v", err)
	}
	same("missing directory")
	// A hash that does not match the stored content.
	if _, err := svc.Restore(ctx, workflows.RestoreRequest{ID: "mine", Version: "1.0.1", ExpectedHash: "sha256:nope"}); !errors.Is(err, workflows.ErrHashMismatch) {
		t.Errorf("expected hash: %v", err)
	}
	same("hash mismatch")
}

func TestRestoreDetectsTamperedHistory(t *testing.T) {
	svc, home := restoreFixture(t)
	p := filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", "1.0.1", "stages/one/instructions.md")
	if err := os.WriteFile(p, []byte("injected instructions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := snapshotTree(t, home.WorkflowsDir())
	_, err := svc.Restore(context.Background(), workflows.RestoreRequest{ID: "mine", Version: "1.0.1"})
	if !errors.Is(err, workflows.ErrTamperedHistory) || !strings.Contains(err.Error(), "1.0.1") {
		t.Fatalf("tampered: %v", err)
	}
	after := snapshotTree(t, home.WorkflowsDir())
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
}

func TestRestoreOfInstalledContentIsNoOp(t *testing.T) {
	svc, home := restoreFixture(t)
	before := snapshotTree(t, home.WorkflowsDir())
	res, err := svc.Restore(context.Background(), workflows.RestoreRequest{ID: "mine", Version: "1.0.3"})
	if err != nil || !res.NoOp || res.Version != "1.0.3" {
		t.Fatalf("restore of the installed version: %+v %v", res, err)
	}
	after := snapshotTree(t, home.WorkflowsDir())
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed", k)
		}
	}
	// Identical content under an older version number is also a no-op: make
	// 1.0.4 equal to 1.0.2 by installing 1.0.2's text, then restore 1.0.2.
	if _, err := svc.Install(context.Background(), workflows.InstallRequest{DraftDir: mkDraft(t, "mine", "rev 2", "one"), ID: "mine"}); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Restore(context.Background(), workflows.RestoreRequest{ID: "mine", Version: "1.0.2"})
	if err != nil || !res.NoOp {
		t.Errorf("same content as installed: %+v %v", res, err)
	}
}

func TestRestoreRunsLintOnStoredContent(t *testing.T) {
	svc, home := restoreFixture(t)
	// Make version 1.0.0's stored content fail the linter (its stage folder
	// vanishes) while keeping its index hash valid: rewrite the entry.
	inst, _ := home.Installed("mine")
	broken := filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", "1.0.0")
	if err := os.RemoveAll(filepath.Join(broken, "stages")); err != nil {
		t.Fatal(err)
	}
	snap, err := home.HistoryVersion("mine", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	for i := range inst.Index {
		if inst.Index[i].Version == "1.0.0" {
			inst.Index[i].Hash = workflow.ContentHash(snap)
		}
	}
	// Commit a no-change reinstall of the same folder to persist the index:
	// write it directly, as a hand-fixed index would be.
	writeIndexFile(t, home, "mine", inst.Index)
	_, err = svc.Restore(context.Background(), workflows.RestoreRequest{ID: "mine", Version: "1.0.0"})
	var le *workflows.LintError
	if !errors.As(err, &le) {
		t.Fatalf("restore with lint errors: %v", err)
	}
}

func writeIndexFile(t *testing.T, home *fsstore.Home, id string, entries []workflow.HistoryEntry) {
	t.Helper()
	var b strings.Builder
	b.WriteString("versions:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  - version: %s\n    date: %s\n    hash: %s\n    note: %q\n", e.Version, e.Date, e.Hash, e.Note)
	}
	p := filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, id, fsstore.HistoryIndex)
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRestoreLegacyVersion(t *testing.T) {
	svc, home := setupHome(t)
	writeFolder(t, installed(home, "old"), map[string]string{
		"workflow.yaml":              "version: 1\nid: old\nname: Old\ndescription: d\nworkflow_version: 2\nstages: [one]\n",
		"stages/one/stage.yaml":      "version: 1\nid: one\nname: one\nskill: one\ndescription: d\noutputs: [one.md]\n",
		"stages/one/instructions.md": "old\n",
		fsstore.CustomMarker:         "{\"custom\": true}\n",
	})
	install(t, svc, "old", mkDraft(t, "old", "new", "one"), "")
	inst, _ := home.Installed("old")
	legacy := inst.Index[1].Version
	res, err := svc.Restore(context.Background(), workflows.RestoreRequest{ID: "old", Version: legacy})
	if err != nil || res.Version != "1.0.1" {
		t.Fatalf("restore of %s: %+v %v", legacy, res, err)
	}
	if got := readFile(t, filepath.Join(installed(home, "old"), "stages/one/instructions.md")); got != "old\n" {
		t.Errorf("content: %q", got)
	}
}

func TestInstallIgnoresTheDraftsOwnVersion(t *testing.T) {
	svc, _ := setupHome(t)
	// An unquoted number would fail the schema, but install replaces it.
	dir := mkDraft(t, "mine", "x", "one")
	p := filepath.Join(dir, "workflow.yaml")
	b, _ := os.ReadFile(p)
	if err := os.WriteFile(p, []byte(strings.Replace(string(b), "workflow_version: 9.9.9", "workflow_version: 7", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if res := install(t, svc, "mine", dir, ""); res.Version != "1.0.0" {
		t.Errorf("version: %s", res.Version)
	}
}

// M3: a hand-edited workflow_version in the installed folder does not make
// the next install collide with the history.
func TestInstallAfterHandEditedVersion(t *testing.T) {
	svc, home := setupHome(t)
	install(t, svc, "mine", mkDraft(t, "mine", "v1", "one"), "")
	install(t, svc, "mine", mkDraft(t, "mine", "v2", "one"), "") // installed 1.0.1, history 1.0.0
	p := filepath.Join(installed(home, "mine"), "workflow.yaml")
	b := readFile(t, p)
	if err := os.WriteFile(p, []byte(strings.Replace(b, "workflow_version: 1.0.1", "workflow_version: 1.0.0", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	res := install(t, svc, "mine", mkDraft(t, "mine", "v3", "one"), "")
	if res.Version != "1.0.2" {
		t.Errorf("version: %s", res.Version)
	}
	inst, _ := home.Installed("mine")
	if got := indexVersions(t, home, "mine"); strings.Join(got, ",") != "1.0.2,1.0.1,1.0.0" {
		t.Errorf("index: %v", got)
	}
	if len(inst.Index) != 3 || len(historyDirs(t, home, "mine")) != 2 {
		t.Errorf("index/dirs out of step: %+v %v", inst.Index, historyDirs(t, home, "mine"))
	}
	// The replaced folder is stored under the index head's name.
	if _, err := os.Stat(filepath.Join(home.WorkflowsDir(), fsstore.HistoryDir, "mine", "1.0.1", "workflow.yaml")); err != nil {
		t.Errorf("1.0.1 must hold the replaced folder: %v", err)
	}
}
