package creator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/app/creator"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func TestStartCreate(t *testing.T) { // R3.S1, R3.S2, R3.S3, R4.S2
	ctx := context.Background()
	f := newFixture(t)
	tk, err := f.cr.Start(ctx, f.env, workflow.CreatorRequest{Mode: workflow.CreatorCreate})
	if err != nil {
		t.Fatal(err)
	}
	if tk.Key != "LOCAL-1" || tk.Title != creator.NewTitle {
		t.Fatalf("%+v", tk)
	}
	got, err := f.home.GetTask(f.repo, tk.Key)
	if err != nil || got.Workflow == nil || got.Workflow.ID != workflow.CreatorID || got.Workflow.ResolvedHash == "" {
		t.Fatalf("workflow not selected: %+v %v", got.Workflow, err)
	}
	if st, err := os.Stat(tk.Worktree.Path); err != nil || !st.IsDir() {
		t.Fatalf("worktree: %v", err)
	}
	hint, err := os.ReadFile(filepath.Join(f.taskDir(tk.Key), "workflow-request.md"))
	if err != nil {
		t.Fatal(err)
	}
	req, err := workflow.ParseCreatorRequest(string(hint))
	if err != nil || req.Mode != workflow.CreatorCreate || req.Workflow != "" {
		t.Errorf("hint %+v %v", req, err)
	}
	if _, err := os.Stat(filepath.Join(f.taskDir(tk.Key), "reference")); err == nil {
		t.Error("create mode wrote reference/")
	}
	// The first stage is available.
	st, ok, _, err := f.wf.Next(ctx, f.env, tk.Key)
	if err != nil || !ok || st.ID != "intent" {
		t.Errorf("next: %+v %v %v", st, ok, err)
	}
}

func TestStartTwiceGivesTwoTasks(t *testing.T) { // R3.S5
	ctx := context.Background()
	f := newFixture(t)
	a, err := f.cr.Start(ctx, f.env, workflow.CreatorRequest{Mode: workflow.CreatorCreate})
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.cr.Start(ctx, f.env, workflow.CreatorRequest{Mode: workflow.CreatorCreate})
	if err != nil {
		t.Fatal(err)
	}
	if a.Key == b.Key || a.Worktree.Path == b.Worktree.Path {
		t.Errorf("%s %s", a.Key, b.Key)
	}
}

func installFlow(t *testing.T, f *fixture, id, body string, stages ...string) workflows.InstallResult {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, dir, id, body, stages...)
	res, err := f.wf.Install(context.Background(), workflows.InstallRequest{DraftDir: dir, ID: id, Note: "n " + body})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestStartEditStagesReference(t *testing.T) { // R4.S3, R4.S4, R3.S1
	ctx := context.Background()
	f := newFixture(t)
	installFlow(t, f, "my-flow", "one", "alpha", "beta")
	installFlow(t, f, "my-flow", "two", "alpha", "beta")
	tk, err := f.cr.Start(ctx, f.env, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "my-flow"})
	if err != nil {
		t.Fatal(err)
	}
	if tk.Title != "Edit workflow: my-flow" {
		t.Errorf("title %q", tk.Title)
	}
	dir := f.taskDir(tk.Key)
	hint, _ := os.ReadFile(filepath.Join(dir, "workflow-request.md"))
	req, err := workflow.ParseCreatorRequest(string(hint))
	if err != nil || req.Mode != workflow.CreatorEdit || req.Workflow != "my-flow" {
		t.Errorf("hint %+v %v", req, err)
	}
	inst, _ := f.home.Installed("my-flow")
	for _, file := range inst.Snapshot.Files {
		b, err := os.ReadFile(filepath.Join(dir, "reference", "current", filepath.FromSlash(file.Path)))
		if err != nil || string(b) != string(file.Data) {
			t.Errorf("current/%s: %v", file.Path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "reference", "current", ".custom.json")); err == nil {
		t.Error("marker copied into reference/current")
	}
	if len(inst.Index) != 2 {
		t.Fatalf("index %+v", inst.Index)
	}
	prev := inst.Index[1].Version
	hist, err := f.home.HistoryVersion("my-flow", prev)
	if err != nil || len(hist.Files) == 0 {
		t.Fatalf("history: %v", err)
	}
	for _, file := range hist.Files {
		b, err := os.ReadFile(filepath.Join(dir, "reference", "history", prev, filepath.FromSlash(file.Path)))
		if err != nil || string(b) != string(file.Data) {
			t.Errorf("history/%s/%s: %v", prev, file.Path, err)
		}
	}
	idx, err := os.ReadFile(filepath.Join(dir, "reference", "history", "index.yaml"))
	if err != nil || !strings.Contains(string(idx), prev) || !strings.Contains(string(idx), "n two") {
		t.Errorf("index.yaml: %q %v", idx, err)
	}
	// The staged index is valid for the schema and decodes to the installed entries.
	if err := fsstore.ValidateYAML(fsstore.SchemaHistoryIndex, idx); err != nil {
		t.Errorf("index.yaml fails the schema: %v", err)
	}
	var parsed struct {
		Versions []workflow.HistoryEntry `yaml:"versions"`
	}
	if err := yaml.Unmarshal(idx, &parsed); err != nil || !reflect.DeepEqual(parsed.Versions, inst.Index) {
		t.Errorf("index.yaml decodes to %+v (%v), installed %+v", parsed.Versions, err, inst.Index)
	}
}

func TestStartEditWithoutHistory(t *testing.T) { // R4.S5
	f := newFixture(t)
	installFlow(t, f, "solo", "x", "only")
	tk, err := f.cr.Start(context.Background(), f.env, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "solo"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(f.taskDir(tk.Key), "reference", "history", "index.yaml"))
	if err != nil || !strings.HasPrefix(string(b), "versions:") {
		t.Errorf("%q %v", b, err)
	}
}

func TestStartEditRefusals(t *testing.T) { // R4.S6, R4.S7
	ctx := context.Background()
	f := newFixture(t)
	cases := []workflow.CreatorRequest{
		{Mode: workflow.CreatorEdit, Workflow: "missing"},              // not installed
		{Mode: workflow.CreatorEdit, Workflow: "software-development"}, // built-in, not custom
		{Mode: workflow.CreatorEdit, Workflow: workflow.CreatorID},
		{Mode: workflow.CreatorEdit, Workflow: "a\nmode: create"},
		{Mode: workflow.CreatorRestore, Workflow: "x"},
	}
	for _, c := range cases {
		if _, err := f.cr.Start(ctx, f.env, c); err == nil {
			t.Errorf("%+v started", c)
		}
	}
	if tks, _ := f.tasks.List(ctx, f.env); len(tks) != 0 {
		t.Errorf("refused starts created tasks: %+v", tks)
	}
	if _, err := f.cr.Start(ctx, f.env, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "missing"}); !errors.Is(err, creator.ErrNotEditable) {
		t.Errorf("error %v", err)
	}
}

type stubTasks struct{ created int }

func (s *stubTasks) CreateManual(_ context.Context, _ environment.Environment, title, _ string) (task.Task, error) {
	s.created++
	return task.Task{Key: "LOCAL-1", Title: title}, nil
}

type failSelect struct{}

func (failSelect) Select(context.Context, environment.Environment, string, string) error {
	return errors.New("cannot resolve")
}

type recordFiles struct{ names []string }

func (r *recordFiles) WriteArtifact(_, _, name, _ string) error {
	r.names = append(r.names, name)
	return nil
}

func TestStartSelectFails(t *testing.T) { // R3.S6
	ts, files := &stubTasks{}, &recordFiles{}
	cr := creator.New(ts, failSelect{}, nil, files)
	tk, err := cr.Start(context.Background(), environment.Environment{}, workflow.CreatorRequest{Mode: workflow.CreatorCreate})
	if err == nil || !strings.Contains(err.Error(), "cannot resolve") {
		t.Fatalf("error %v", err)
	}
	if tk.Key != "LOCAL-1" || ts.created != 1 {
		t.Errorf("the created task must be returned: %+v", tk)
	}
	if len(files.names) != 0 {
		t.Errorf("files written after a failed select: %v", files.names)
	}
}
