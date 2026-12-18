package creator_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// awaitInstall writes install.md (with note under "## Change note") into the
// task folder and lets the engine see it, so the install stage awaits approval.
func awaitInstall(t *testing.T, f *fixture, key, note string) {
	t.Helper()
	md := "# Install\n\n## Final structure\nx\n\n## Change note\n" + note + "\n\n## Approval\nGrimoire installs the draft after the developer approves.\n"
	if err := f.home.WriteArtifact(f.repo, key, "install.md", md); err != nil {
		t.Fatal(err)
	}
	if _, err := f.wf.ScanArtifacts(context.Background(), f.env, key); err != nil {
		t.Fatal(err)
	}
}

func stageState(t *testing.T, f *fixture, key, stage string) workflow.StageState {
	t.Helper()
	tk, err := f.home.GetTask(f.repo, key)
	if err != nil {
		t.Fatal(err)
	}
	return tk.Workflow.State(stage).State
}

func startTask(t *testing.T, f *fixture, req workflow.CreatorRequest) task.Task {
	t.Helper()
	tk, err := f.cr.Start(context.Background(), f.env, req)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

var createReq = workflow.CreatorRequest{Mode: workflow.CreatorCreate}

func TestApproveInstallCreates(t *testing.T) { // R7.S1, R7.S8
	ctx := context.Background()
	f := newFixture(t)
	tk := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "fresh-flow", "x", "only")
	awaitInstall(t, f, tk.Key, "First version")
	res, err := f.approveInstall(tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Notice, "fresh-flow installed as version 1.0.0") {
		t.Errorf("notice %q", res.Notice)
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.Approved {
		t.Errorf("state %s", got)
	}
	inst, _ := f.home.Installed("fresh-flow")
	if !inst.Exists || !inst.Custom || inst.Index[0].Note != "First version" {
		t.Errorf("%+v", inst)
	}
	list, _ := f.wf.List(ctx, f.env)
	found := false
	for _, s := range list {
		if s.ID == "fresh-flow" && s.Custom {
			found = true
		}
	}
	if !found {
		t.Error("not listed as custom")
	}
}

func TestApproveInstallNoteForms(t *testing.T) { // R7.S8
	for note, want := range map[string]string{"none": "", "None.": "", "": "", "(optional, one line, or \"none\")": "", "Added a gate": "Added a gate", "#54 add a gate": "#54 add a gate"} {
		f := newFixture(t)
		tk := startTask(t, f, createReq)
		writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "note-flow", "x", "only")
		awaitInstall(t, f, tk.Key, note)
		if _, err := f.approveInstall(tk.Key); err != nil {
			t.Fatalf("%q: %v", note, err)
		}
		inst, _ := f.home.Installed("note-flow")
		got := inst.Index[0].Note
		if want == "" {
			if got != workflow.DefaultNote {
				t.Errorf("%q: note %q, want the default", note, got)
			}
		} else if got != want {
			t.Errorf("%q: note %q", note, got)
		}
	}
}

func TestApproveInstallFailuresLeaveStageUnapproved(t *testing.T) { // R7.S4, R7.S9
	f := newFixture(t)

	// No draft at all.
	tk := startTask(t, f, createReq)
	awaitInstall(t, f, tk.Key, "none")
	if _, err := f.approveInstall(tk.Key); err == nil {
		t.Fatal("approved without a draft")
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.AwaitingApproval {
		t.Errorf("state %s", got)
	}

	// A draft that lists a stage it does not have.
	draft := filepath.Join(f.taskDir(tk.Key), "draft")
	writeDraft(t, draft, "bad-flow", "x", "only")
	if err := os.WriteFile(filepath.Join(draft, "workflow.yaml"), []byte("version: 1\nid: bad-flow\nname: Bad\ndescription: A bad flow.\nworkflow_version: 1.0.0\nstages: [only, ghost]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.approveInstall(tk.Key); err == nil {
		t.Fatal("approved a draft with lint errors")
	}
	if inst, _ := f.home.Installed("bad-flow"); inst.Exists {
		t.Error("installed despite the error")
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.AwaitingApproval {
		t.Errorf("state %s", got)
	}
	// Fixing the draft lets the same approval succeed.
	writeDraft(t, draft, "bad-flow", "fixed", "only")
	if _, err := f.approveInstall(tk.Key); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.Approved {
		t.Errorf("state %s", got)
	}

	// A restore hint is refused.
	rt := startTask(t, f, createReq)
	if err := f.home.WriteArtifact(f.repo, rt.Key, "workflow-request.md", "mode: restore\nworkflow: bad-flow\n"); err != nil {
		t.Fatal(err)
	}
	writeDraft(t, filepath.Join(f.taskDir(rt.Key), "draft"), "bad-flow", "again", "only")
	awaitInstall(t, f, rt.Key, "none")
	if _, err := f.approveInstall(rt.Key); err == nil {
		t.Error("restore approved")
	}
	if got := stageState(t, f, rt.Key, "install"); got != workflow.AwaitingApproval {
		t.Errorf("state %s", got)
	}
}

func TestApproveInstallStageNotReadyInstallsNothing(t *testing.T) { // approval probe runs before install
	f := newFixture(t)
	tk := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "early-flow", "x", "only")
	if err := f.home.WriteArtifact(f.repo, tk.Key, "install.md", "# Install\n"); err != nil {
		t.Fatal(err)
	}
	// ScanArtifacts not run: the stage is still pending, not awaiting approval.
	if _, err := f.approveInstall(tk.Key); err == nil {
		t.Fatal("approved a pending stage")
	}
	if inst, _ := f.home.Installed("early-flow"); inst.Exists {
		t.Error("installed although the stage could not be approved")
	}
}

func TestApproveInstallEdit(t *testing.T) { // R7.S2, R7.S3, R7.S5
	f := newFixture(t)
	installFlow(t, f, "edit-me", "v1", "alpha", "beta")

	// Changed draft: a new version, history kept.
	tk := startTask(t, f, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "edit-me"})
	draft := filepath.Join(f.taskDir(tk.Key), "draft")
	writeDraft(t, draft, "edit-me", "v2", "alpha", "beta", "gamma")
	awaitInstall(t, f, tk.Key, "Added gamma")
	res, err := f.approveInstall(tk.Key)
	if err != nil || !strings.Contains(res.Notice, "version 1.0.1") {
		t.Fatalf("%+v %v", res, err)
	}
	inst, _ := f.home.Installed("edit-me")
	if len(inst.Index) != 2 || inst.Index[0].Note != "Added gamma" || len(inst.Stages) != 3 {
		t.Errorf("%+v", inst)
	}

	// A draft for another id is refused.
	other := startTask(t, f, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "edit-me"})
	writeDraft(t, filepath.Join(f.taskDir(other.Key), "draft"), "another-id", "x", "only")
	awaitInstall(t, f, other.Key, "none")
	_, err = f.approveInstall(other.Key)
	if err == nil || !strings.Contains(err.Error(), "edit-me") || !strings.Contains(err.Error(), "another-id") {
		t.Errorf("id mismatch: %v", err)
	}
	if inst, _ := f.home.Installed("another-id"); inst.Exists {
		t.Error("installed under another id")
	}

	// An unchanged draft is a no-op that is still approved.
	same := startTask(t, f, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "edit-me"})
	cur, _ := f.home.Installed("edit-me")
	for _, file := range cur.Snapshot.Files {
		p := filepath.Join(f.taskDir(same.Key), "draft", filepath.FromSlash(file.Path))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, file.Data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	awaitInstall(t, f, same.Key, "none")
	res, err = f.approveInstall(same.Key)
	if err != nil || !strings.Contains(res.Notice, "nothing changed") {
		t.Fatalf("%+v %v", res, err)
	}
	after, _ := f.home.Installed("edit-me")
	if after.Version != cur.Version || len(after.Index) != len(cur.Index) {
		t.Errorf("version moved: %s -> %s", cur.Version, after.Version)
	}
	if got := stageState(t, f, same.Key, "install"); got != workflow.Approved {
		t.Errorf("state %s", got)
	}
}

func TestOtherWorkflowsInstallStageDoesNotInstall(t *testing.T) { // R7.S7
	ctx := context.Background()
	f := newFixture(t)
	// A custom workflow with a stage called "install" and an approval.
	dir := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, dir, "has-install", "x", "install")
	if err := os.WriteFile(filepath.Join(dir, "stages", "install", "stage.yaml"),
		[]byte("version: 1\nid: install\nname: Install\nskill: install\ndescription: Do the install step.\noutputs: [install.md]\napproval: after\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.wf.Install(ctx, installReq(dir, "has-install")); err != nil {
		t.Fatal(err)
	}
	tk, err := f.tasks.CreateManual(ctx, f.env, "other", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, tk.Key, "has-install"); err != nil {
		t.Fatal(err)
	}
	// A draft folder that would install if the creator rule leaked.
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "leaked-flow", "x", "only")
	awaitInstall(t, f, tk.Key, "none")
	res, err := f.approveInstall(tk.Key)
	if err != nil || res.Notice != "" {
		t.Fatalf("%+v %v", res, err)
	}
	if inst, _ := f.home.Installed("leaked-flow"); inst.Exists {
		t.Error("another workflow's install stage installed a draft")
	}
}

func TestApproveInstallReportsWarnings(t *testing.T) { // R7.S6
	f := newFixture(t)
	tk := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "warn-flow", "x", "only") // no gate: the linter warns
	awaitInstall(t, f, tk.Key, "none")
	res, err := f.approveInstall(tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Notice, "lint warning") {
		t.Errorf("notice %q", res.Notice)
	}
}

func TestApproveInstallNeedsTheShownHash(t *testing.T) { // R7.S10, R7.S12
	ctx := context.Background()
	f := newFixture(t)
	tk := startTask(t, f, createReq)
	draft := filepath.Join(f.taskDir(tk.Key), "draft")
	writeDraft(t, draft, "late-flow", "before", "only")
	awaitInstall(t, f, tk.Key, "none")

	// No hash: refused, nothing installed.
	if _, err := f.wf.ApproveStage(ctx, f.env, tk.Key, "install", workflows.ApproveOptions{}); !errors.Is(err, workflows.ErrDraftNotReviewed) {
		t.Fatalf("no hash: %v", err)
	}
	// The old Approve entry point can't approve the creator's install stage either.
	if err := f.wf.Approve(ctx, f.env, tk.Key, "install"); !errors.Is(err, workflows.ErrDraftNotReviewed) {
		t.Fatalf("Approve: %v", err)
	}
	shown, err := f.wf.ReviewDraft(ctx, f.env, tk.Key)
	if err != nil || shown.Hash == "" {
		t.Fatalf("review: %+v %v", shown, err)
	}
	// The agent changes the draft after it was shown: the old hash is refused.
	writeDraft(t, draft, "late-flow", "after", "only")
	_, err = f.wf.ApproveStage(ctx, f.env, tk.Key, "install", workflows.ApproveOptions{DraftHash: shown.Hash})
	if !errors.Is(err, workflows.ErrHashMismatch) || !strings.Contains(err.Error(), "review it again") || strings.Contains(err.Error(), "approved") {
		t.Fatalf("stale hash: %v", err)
	}
	if inst, _ := f.home.Installed("late-flow"); inst.Exists {
		t.Fatal("installed a draft nobody was shown")
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.AwaitingApproval {
		t.Errorf("state %s", got)
	}
	// Reviewing again and approving with the new hash installs the new draft.
	if _, err := f.approveInstall(tk.Key); err != nil {
		t.Fatal(err)
	}
	inst, _ := f.home.Installed("late-flow")
	b, _ := inst.Snapshot.File("stages/only/instructions.md")
	if !strings.Contains(string(b), "after") || strings.Contains(string(b), "before") {
		t.Errorf("installed %q", b)
	}
}

func TestCreateRefusesAnInstalledID(t *testing.T) { // R7.S11
	ctx := context.Background()
	f := newFixture(t)
	installFlow(t, f, "taken", "v1", "only")
	tk := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "taken", "v2", "only")
	awaitInstall(t, f, tk.Key, "none")
	r, _ := f.wf.ReviewDraft(ctx, f.env, tk.Key)
	if r.Hash != "" || len(r.Problems) == 0 || !strings.Contains(strings.Join(r.Problems, ";"), "already installed") {
		t.Errorf("review: %+v", r)
	}
	_, err := f.approveInstall(tk.Key)
	if !errors.Is(err, workflows.ErrDraftNotReviewed) || !strings.Contains(err.Error(), "edit session") {
		t.Fatalf("approve: %v", err)
	}
	// Even with a hash quoted by hand, create mode refuses (the check runs on the installed snapshot).
	dir := filepath.Join(f.taskDir(tk.Key), "draft")
	snap, _, _ := f.home.ReadDraft(dir)
	_, err = f.wf.ApproveStage(ctx, f.env, tk.Key, "install", workflows.ApproveOptions{DraftHash: workflow.ContentHash(snap)})
	if !errors.Is(err, workflows.ErrAlreadyInstalled) {
		t.Fatalf("forced hash: %v", err)
	}
	inst, _ := f.home.Installed("taken")
	if inst.Version != "1.0.0" {
		t.Errorf("replaced: %s", inst.Version)
	}
}

func TestReviewDraft(t *testing.T) { // R7.S13
	ctx := context.Background()
	f := newFixture(t)

	// No draft: a problem, no hash, no error.
	tk := startTask(t, f, createReq)
	r, err := f.wf.ReviewDraft(ctx, f.env, tk.Key)
	if err != nil || r.Hash != "" || len(r.Problems) == 0 {
		t.Fatalf("no draft: %+v %v", r, err)
	}

	// A new workflow: id, stages, hash, a warning (no gate), no replacement.
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "rev-flow", "x", "alpha", "beta")
	r, err = f.wf.ReviewDraft(ctx, f.env, tk.Key)
	if err != nil || r.ID != "rev-flow" || r.Mode != workflow.CreatorCreate || r.Hash == "" || r.Replaces != "" ||
		strings.Join(r.Stages, ",") != "alpha,beta" || len(r.Warnings) == 0 || len(r.Problems) != 0 {
		t.Fatalf("new: %+v %v", r, err)
	}

	// An edit of an installed workflow says which version it replaces.
	installFlow(t, f, "rev-flow", "v1", "alpha")
	et := startTask(t, f, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "rev-flow"})
	writeDraft(t, filepath.Join(f.taskDir(et.Key), "draft"), "rev-flow", "v2", "alpha", "beta")
	r, err = f.wf.ReviewDraft(ctx, f.env, et.Key)
	if err != nil || r.Replaces != "1.0.0" || r.Hash == "" || r.Mode != workflow.CreatorEdit {
		t.Fatalf("edit: %+v %v", r, err)
	}
}

func TestApproveInstallEditReportsInFlightTasks(t *testing.T) { // R7.S2
	ctx := context.Background()
	f := newFixture(t)
	installFlow(t, f, "busy-flow", "v1", "alpha", "beta")
	// A task of that workflow with progress in "beta".
	u, err := f.tasks.CreateManual(ctx, f.env, "in flight", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, u.Key, "busy-flow"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.wf.OnPrompt(ctx, f.env, u.Key, "/grimoire:beta"); err != nil {
		t.Fatal(err)
	}
	// Editing the workflow so that "beta" disappears warns about that task.
	tk := startTask(t, f, workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: "busy-flow"})
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "busy-flow", "v2", "alpha")
	awaitInstall(t, f, tk.Key, "none")
	res, err := f.approveInstall(tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Notice, u.Key) || !strings.Contains(res.Notice, "beta") {
		t.Errorf("notice %q", res.Notice)
	}
}

func TestReviewEscapesAgentText(t *testing.T) { // R2-1
	f := newFixture(t)
	tk := startTask(t, f, createReq)
	draft := filepath.Join(f.taskDir(tk.Key), "draft")
	if err := os.MkdirAll(draft, 0o755); err != nil {
		t.Fatal(err)
	}
	yaml := "version: 1\nid: \"bad\\e[2Jid\\u202e\"\nname: x\ndescription: x\nstages: [\"one\\nFORGED\", \"two\\e[31m\"]\n"
	if err := os.WriteFile(filepath.Join(draft, "workflow.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := f.wf.ReviewDraft(context.Background(), f.env, tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	all := append([]string{r.ID, r.Replaces}, r.Stages...)
	all = append(all, r.Problems...)
	if len(r.Stages) != 2 || r.ID == "" || len(r.Problems) == 0 {
		t.Fatalf("review: %+v", r)
	}
	for _, s := range all {
		if strings.ContainsAny(s, "\x1b\n\r\u202e") {
			t.Errorf("unescaped text in the review: %q", s)
		}
	}
	if !strings.Contains(r.ID, `\x1b`) || !strings.Contains(r.Stages[0], `\x0a`) {
		t.Errorf("not escaped as text: %q %q", r.ID, r.Stages[0])
	}
}

// failOnceStore is a task store whose next SaveTask fails.
type failOnceStore struct {
	*fsstore.Home
	armed bool
}

func (s *failOnceStore) SaveTask(repo string, t task.Task) error {
	if s.armed {
		s.armed = false
		return errors.New("disk full")
	}
	return s.Home.SaveTask(repo, t)
}

func TestCreateApprovalRetryAfterPartialFailure(t *testing.T) { // R2-2
	ctx := context.Background()
	f := newFixture(t)
	store := &failOnceStore{Home: f.home}
	f.wf = workflows.New(f.home, f.home, store, "juan", nil).WithInstaller(f.home)
	tk := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "draft"), "retry-flow", "x", "only")
	awaitInstall(t, f, tk.Key, "none")

	// The install is committed, then saving the approval fails.
	store.armed = true
	if _, err := f.approveInstall(tk.Key); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("first approval: %v", err)
	}
	inst, _ := f.home.Installed("retry-flow")
	if !inst.Exists || inst.Version != "1.0.0" {
		t.Fatalf("installed: %+v", inst)
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.AwaitingApproval {
		t.Fatalf("state %s", got)
	}
	// The review says so, and approving again records the approval without a new version.
	r, _ := f.wf.ReviewDraft(ctx, f.env, tk.Key)
	if !r.SameAsInstalled || r.Hash == "" || len(r.Problems) != 0 {
		t.Fatalf("review: %+v", r)
	}
	res, err := f.approveInstall(tk.Key)
	if err != nil || !strings.Contains(res.Notice, "nothing changed") {
		t.Fatalf("retry: %+v %v", res, err)
	}
	after, _ := f.home.Installed("retry-flow")
	if after.Version != "1.0.0" || len(after.Index) != 1 {
		t.Errorf("a new version was made: %+v", after)
	}
	if got := stageState(t, f, tk.Key, "install"); got != workflow.Approved {
		t.Errorf("state %s", got)
	}
	// A different draft for the same id is still refused in create mode.
	other := startTask(t, f, createReq)
	writeDraft(t, filepath.Join(f.taskDir(other.Key), "draft"), "retry-flow", "different", "only")
	awaitInstall(t, f, other.Key, "none")
	if _, err := f.approveInstall(other.Key); err == nil || !strings.Contains(err.Error(), "already installed") {
		t.Errorf("different draft: %v", err)
	}
}
