package auditor_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// auditYAML renders a valid audit.yaml with the given level for every
// dimension (the totals are then 0, 25, 50, 75 or 100).
func auditYAML(level int) string {
	var b strings.Builder
	b.WriteString("rubric_version: 1\nmodel: test-model\nlevels:\n")
	for _, d := range workflow.AuditDimensions {
		fmt.Fprintf(&b, "  - { dimension: %s, level: %d, reason: \"stages/one/instructions.md\" }\n", d.ID, level)
	}
	b.WriteString("findings:\n  - { rule: SPEC-1, severity: warning, stage: one, message: \"vague step\", dimension: specificity, suggestion: \"say what done means\" }\n")
	return b.String()
}

func (f *fixture) write(t *testing.T, key, name, content string) {
	t.Helper()
	p := filepath.Join(f.taskDir(key), filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// awaitAccept writes accept.md (with the note) and lets the engine see it.
func (f *fixture) awaitAccept(t *testing.T, key, note string) {
	t.Helper()
	f.write(t, key, "accept.md", "# Accept\n\n## Change note\n"+note+"\n\n## Approval\nGrimoire stores the record.\n")
	if _, err := f.wf.ScanArtifacts(context.Background(), f.env, key); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) approve(key string) (workflows.ApproveResult, error) {
	ctx := context.Background()
	r, err := f.wf.ReviewAudit(ctx, f.env, key)
	if err != nil {
		return workflows.ApproveResult{}, err
	}
	return f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: r.Hash})
}

func (f *fixture) stage(t *testing.T, key string) workflow.StageState {
	t.Helper()
	tk, err := f.home.GetTask(f.repo, key)
	if err != nil {
		t.Fatal(err)
	}
	return tk.Workflow.State("accept").State
}

func (f *fixture) record(t *testing.T, id string) (workflow.AuditRecord, bool) {
	t.Helper()
	rec, ok, err := f.home.ReadAudit(id)
	if err != nil {
		t.Fatal(err)
	}
	return rec, ok
}

// startCustom installs my-flow, starts its audit and writes a valid audit.yaml
// and a changed proposal.
func (f *fixture) startCustom(t *testing.T, level int, proposal bool) string {
	t.Helper()
	f.installCustom(t, "my-flow")
	tk, err := f.au.Start(context.Background(), f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, tk.Key, "audit.yaml", auditYAML(level))
	if proposal {
		writeDraft(t, filepath.Join(f.taskDir(tk.Key), "proposed"), "my-flow", "Be more careful, and say when done.", "one", "two")
	}
	return tk.Key
}

// R8.S1, R8.S9, R11.S2: a custom edit installs and the record is stored.
func TestAcceptInstallsACustomEdit(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "tuned the steps")
	before, _ := f.home.Installed("my-flow")

	rv, err := f.wf.ReviewAudit(ctx, f.env, key)
	if err != nil || rv.Hash == "" || rv.Total != 75 || rv.Band != workflow.BandNeedsWork || !rv.HasProposal || rv.Diff == "" || len(rv.Dimensions) != 8 || rv.FindingWarnings != 1 {
		t.Fatalf("review %+v %v", rv, err)
	}
	if strings.Contains(rv.Diff, "workflow_version") {
		t.Error("the diff shows the version line")
	}
	res, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Notice, "my-flow installed as version 1.0.1") || !strings.Contains(res.Notice, "75 (Needs work)") {
		t.Errorf("notice %q", res.Notice)
	}
	if f.stage(t, key) != workflow.Approved {
		t.Errorf("state %s", f.stage(t, key))
	}
	after, _ := f.home.Installed("my-flow")
	if after.Version != "1.0.1" || len(after.Index) != 2 || after.Index[0].Note != "tuned the steps" {
		t.Errorf("%+v", after.Index)
	}
	rec, ok := f.record(t, "my-flow")
	if !ok || rec.Total != 75 || rec.Kind != workflow.AuditCustom || rec.Model != "test-model" || rec.Hash != workflow.ContentHash(before.Snapshot) {
		t.Errorf("record %+v ok=%v (hash of the audited content %s)", rec, ok, workflow.ContentHash(before.Snapshot))
	}
	if _, err := os.Stat(filepath.Join(f.taskDir(key), "maintainer.diff")); err == nil { // R10.S3
		t.Error("a custom audit wrote maintainer.diff")
	}
}

// R8.S2: no proposal, or an identical one, stores only the record.
func TestAcceptRecordOnly(t *testing.T) {
	f := newFixture(t)
	key := f.startCustom(t, 100, false)
	f.awaitAccept(t, key, "none")
	res, err := f.approve(key)
	if err != nil || !strings.Contains(res.Notice, "record stored, nothing installed") {
		t.Fatalf("%+v %v", res, err)
	}
	if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.0" || len(inst.Index) != 1 {
		t.Errorf("installed changed: %+v", inst)
	}
	if rec, ok := f.record(t, "my-flow"); !ok || rec.Total != 100 {
		t.Errorf("%+v", rec)
	}

	// identical proposal
	f2 := newFixture(t)
	key = f2.startCustom(t, 50, false)
	inst, _ := f2.home.Installed("my-flow")
	for _, file := range inst.Snapshot.Files {
		f2.write(t, key, "proposed/"+file.Path, string(file.Data))
	}
	f2.awaitAccept(t, key, "none")
	rv, _ := f2.wf.ReviewAudit(context.Background(), f2.env, key)
	if !rv.SameAsInstalled || rv.Diff != "" || rv.Hash == "" {
		t.Fatalf("%+v", rv)
	}
	if _, err := f2.approve(key); err != nil {
		t.Fatal(err)
	}
	if inst, _ := f2.home.Installed("my-flow"); inst.Version != "1.0.0" {
		t.Errorf("version %s", inst.Version)
	}
}

// R8.S3: a hash is required and bound to what was shown.
func TestAcceptNeedsTheShownHash(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	if err := f.wf.Approve(ctx, f.env, key, "accept"); err == nil {
		t.Fatal("approved without a hash")
	}
	_, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{})
	if !errors.Is(err, workflows.ErrAuditNotReviewed) {
		t.Fatalf("no hash: %v", err)
	}
	rv, _ := f.wf.ReviewAudit(ctx, f.env, key)
	for name, change := range map[string]func(){
		"audit.yaml": func() { f.write(t, key, "audit.yaml", auditYAML(100)) },
		"proposal": func() {
			f.write(t, key, "proposed/stages/one/instructions.md", "Do the one step and write one.md. Something else entirely.\n")
		},
	} {
		change()
		_, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash})
		if !errors.Is(err, workflows.ErrHashMismatch) || !strings.Contains(err.Error(), "changed after it was shown") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.0" {
		t.Error("something was installed")
	}
	if _, ok := f.record(t, "my-flow"); ok {
		t.Error("a record was stored")
	}
	if f.stage(t, key) == workflow.Approved {
		t.Error("the stage was approved")
	}
}

// R8.S4: the workflow changed since the audit started.
func TestAcceptRefusesAStaleBase(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	other := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, other, "my-flow", "Edited meanwhile with the creator.", "one", "two")
	if _, err := f.wf.Install(ctx, workflows.InstallRequest{DraftDir: other, ID: "my-flow"}); err != nil {
		t.Fatal(err)
	}
	rv, _ := f.wf.ReviewAudit(ctx, f.env, key)
	if rv.Hash != "" || !strings.Contains(strings.Join(rv.Problems, " "), "changed since the audit started") {
		t.Fatalf("%+v", rv)
	}
	if _, err := f.approve(key); !errors.Is(err, workflows.ErrAuditNotReviewed) {
		t.Errorf("approved: %v", err)
	}
	if _, ok := f.record(t, "my-flow"); ok {
		t.Error("a record was stored")
	}
}

// R8.S5: an unacceptable proposal blocks and stores nothing.
func TestAcceptRefusesALintError(t *testing.T) {
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.write(t, key, "proposed/workflow.yaml", "version: 1\nid: my-flow\nname: T\ndescription: A test flow.\nworkflow_version: 1.0.0\nstages: [one, ghost]\n")
	f.awaitAccept(t, key, "none")
	rv, _ := f.wf.ReviewAudit(context.Background(), f.env, key)
	if rv.Hash != "" || len(rv.Blockers()) == 0 {
		t.Fatalf("%+v", rv)
	}
	if _, err := f.approve(key); err == nil {
		t.Fatal("approved")
	}
	if _, ok := f.record(t, "my-flow"); ok || f.stage(t, key) == workflow.Approved {
		t.Error("record or approval written")
	}
}

// R8.S6: a low score and lint warnings do not block.
func TestAcceptIgnoresScoreAndWarnings(t *testing.T) {
	f := newFixture(t)
	key := f.startCustom(t, 0, true)
	f.awaitAccept(t, key, "none")
	rv, _ := f.wf.ReviewAudit(context.Background(), f.env, key)
	if rv.Band != workflow.BandPoor || len(rv.LintWarnings) == 0 || rv.Hash == "" {
		t.Fatalf("%+v", rv)
	}
	if _, err := f.approve(key); err != nil {
		t.Fatal(err)
	}
}

type failOnce struct {
	ports.AuditStore
	failed bool
}

func (s *failOnce) WriteAudit(r workflow.AuditRecord) error {
	if !s.failed {
		s.failed = true
		return errors.New("disk full")
	}
	return s.AuditStore.WriteAudit(r)
}

// R8.S7: the install committed but the record failed; approving again works.
func TestAcceptRetryAfterAPartialFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.wf.WithAuditStore(&failOnce{AuditStore: f.home})
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	rv, _ := f.wf.ReviewAudit(ctx, f.env, key)
	if _, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash}); err == nil || !strings.Contains(err.Error(), "approve again") {
		t.Fatalf("first approval: %v", err)
	}
	if f.stage(t, key) == workflow.Approved {
		t.Fatal("approved without a record")
	}
	if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.1" {
		t.Fatalf("the install did not commit: %s", inst.Version)
	}
	rv2, _ := f.wf.ReviewAudit(ctx, f.env, key)
	if rv2.Hash != rv.Hash || !rv2.SameAsInstalled {
		t.Fatalf("retry review: %+v", rv2)
	}
	if _, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv2.Hash}); err != nil {
		t.Fatal(err)
	}
	if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.1" || len(inst.Index) != 2 {
		t.Errorf("a new version was made: %+v", inst.Index)
	}
	if _, ok := f.record(t, "my-flow"); !ok || f.stage(t, key) != workflow.Approved {
		t.Error("record or approval missing")
	}
}

// R8.S8: a rejection stores nothing.
func TestRejectStoresNothing(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	if err := f.wf.Reject(ctx, f.env, key, "accept", "not now"); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.record(t, "my-flow"); ok {
		t.Error("a record was stored")
	}
	if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.0" {
		t.Error("something was installed")
	}
}

// R8.S10: a stage named accept in another workflow is not an audit.
func TestAcceptStageOfAnotherWorkflowIsUntouched(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	dir := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, dir, "gate-flow", "Ship it carefully.", "accept")
	stageYAML := filepath.Join(dir, "stages", "accept", "stage.yaml")
	b, _ := os.ReadFile(stageYAML)
	if err := os.WriteFile(stageYAML, append(b, []byte("approval: after\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.wf.Install(ctx, workflows.InstallRequest{DraftDir: dir, ID: "gate-flow"}); err != nil {
		t.Fatal(err)
	}
	tk, err := f.tasks.CreateManual(ctx, f.env, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, tk.Key, "gate-flow"); err != nil {
		t.Fatal(err)
	}
	f.write(t, tk.Key, "accept.md", "# Accept\n")
	if _, err := f.wf.ScanArtifacts(ctx, f.env, tk.Key); err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Approve(ctx, f.env, tk.Key, "accept"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.home.AuditsDir()); err == nil {
		t.Error("an audit folder appeared")
	}
}

// builtinAudit starts an audit of bug-fix with a changed proposal.
func (f *fixture) builtinAudit(t *testing.T) (key string, orig ports.InstalledWorkflow) {
	t.Helper()
	tk, err := f.au.Start(context.Background(), f.env, "bug-fix")
	if err != nil {
		t.Fatal(err)
	}
	orig, _ = f.home.Installed("bug-fix")
	for _, file := range orig.Snapshot.Files {
		data := string(file.Data)
		if file.Path == "stages/implementation/instructions.md" {
			data += "\nAdd a test that fails before the fix and passes after it.\n"
		}
		f.write(t, tk.Key, "proposed/"+file.Path, data)
	}
	f.write(t, tk.Key, "audit.yaml", auditYAML(75))
	f.awaitAccept(t, tk.Key, "none")
	return tk.Key, orig
}

// R9 (end to end), R10.S1, R10.S4: a built-in becomes a custom copy and the
// maintainer gets a diff that applies to the release files.
func TestAcceptBuiltinMakesACustomCopyAndAMaintainerDiff(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key, orig := f.builtinAudit(t)
	rv, err := f.wf.ReviewAudit(ctx, f.env, key)
	if err != nil || rv.Hash == "" || !strings.Contains(rv.Diff, "implementation/instructions.md") {
		t.Fatalf("%+v %v", rv, err)
	}
	diff, err := os.ReadFile(filepath.Join(f.taskDir(key), "maintainer.diff"))
	if err != nil || !strings.Contains(string(diff), "--- a/assets/workflows/bug-fix/stages/implementation/instructions.md") {
		t.Fatalf("maintainer.diff: %v\n%s", err, diff)
	}
	// It applies to a checkout whose assets hold the release files.
	chk := t.TempDir()
	for _, file := range orig.Snapshot.Files {
		p := filepath.Join(chk, "assets", "workflows", "bug-fix", filepath.FromSlash(file.Path))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, file.Data, 0o644)
	}
	cmd := exec.Command("git", "apply", "--check", filepath.Join(f.taskDir(key), "maintainer.diff"))
	cmd.Dir = chk
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply --check: %v\n%s", err, out)
	}
	res, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash})
	if err != nil {
		t.Fatal(err)
	}
	inst, _ := f.home.Installed("bug-fix")
	if !inst.Custom || inst.Builtin || len(inst.Index) != 2 || !strings.Contains(res.Notice, "installed as version") {
		t.Errorf("%+v %q", inst.Index, res.Notice)
	}
	if rec, ok := f.record(t, "bug-fix"); !ok || rec.Kind != workflow.AuditBuiltin || rec.Hash != workflow.ContentHash(orig.Snapshot) {
		t.Errorf("record %+v", rec)
	}
	if _, err := os.Stat(filepath.Join(f.repo, "assets")); err == nil { // R10.S4
		t.Error("Grimoire wrote into the repository")
	}
	// the record now says "changed since the audit"
	rec, _ := f.record(t, "bug-fix")
	if due, _ := workflow.AuditDue(rec, workflow.ContentHash(inst.Snapshot)); !due {
		t.Error("the edited copy is not due for a re-audit")
	}
}

// R10.S2: dropping the proposal keeps the diff and stores only the record.
func TestAcceptBuiltinRecordOnlyKeepsTheDiff(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	key, _ := f.builtinAudit(t)
	if _, err := f.wf.ReviewAudit(ctx, f.env, key); err != nil { // writes maintainer.diff
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(f.taskDir(key), "proposed")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.approve(key); err != nil {
		t.Fatal(err)
	}
	if inst, _ := f.home.Installed("bug-fix"); !inst.Builtin || inst.Custom {
		t.Errorf("the built-in changed: %+v", inst)
	}
	if _, err := os.Stat(filepath.Join(f.taskDir(key), "maintainer.diff")); err != nil {
		t.Errorf("the diff is gone: %v", err)
	}
	if _, ok := f.record(t, "bug-fix"); !ok {
		t.Error("no record")
	}
}

// installGateFlow installs a custom workflow whose only stage, accept, has an
// approval, and returns a task using it with accept.md written.
func (f *fixture) gateTask(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, dir, "gate-flow", "Ship it carefully.", "accept")
	stageYAML := filepath.Join(dir, "stages", "accept", "stage.yaml")
	b, _ := os.ReadFile(stageYAML)
	if err := os.WriteFile(stageYAML, append(b, []byte("approval: after\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.wf.Install(ctx, workflows.InstallRequest{DraftDir: dir, ID: "gate-flow"}); err != nil {
		t.Fatal(err)
	}
	tk, err := f.tasks.CreateManual(ctx, f.env, "Other", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, tk.Key, "gate-flow"); err != nil {
		t.Fatal(err)
	}
	f.write(t, tk.Key, "accept.md", "# Accept\n")
	if _, err := f.wf.ScanArtifacts(ctx, f.env, tk.Key); err != nil {
		t.Fatal(err)
	}
	return tk.Key
}

func poorRecord(id, kind string) workflow.AuditRecord {
	rep := workflow.AuditReport{RubricVersion: 1, Model: "m"}
	for _, d := range workflow.AuditDimensions {
		rep.Levels = append(rep.Levels, workflow.AuditLevel{Dimension: d.ID, Level: 0, Reason: "r"})
	}
	return workflow.NewAuditRecord(id, kind, "2020-01-01T00:00:00Z", "sha256:"+strings.Repeat("0", 64), rep)
}

// R15.S1, R15.S2: a record gates nothing, and no audit means no folder.
func TestAdvisoryOnly(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.installCustom(t, "my-flow")
	if _, err := os.Stat(f.home.AuditsDir()); err == nil {
		t.Error("an audits folder exists without an audit")
	}
	gateKey := f.gateTask(t)
	for _, id := range []string{"my-flow", "bug-fix", "gate-flow"} {
		kind := workflow.AuditCustom
		if id == "bug-fix" {
			kind = workflow.AuditBuiltin
		}
		if err := f.home.WriteAudit(poorRecord(id, kind)); err != nil { // Poor, and due (old rubric hash)
			t.Fatal(err)
		}
	}
	other := filepath.Join(t.TempDir(), "draft")
	writeDraft(t, other, "my-flow", "A new version.", "one", "two")
	if _, err := f.wf.Install(ctx, workflows.InstallRequest{DraftDir: other, ID: "my-flow"}); err != nil {
		t.Errorf("a Poor, due record blocked an install: %v", err)
	}
	if _, err := f.wf.Restore(ctx, workflows.RestoreRequest{ID: "my-flow", Version: "1.0.0"}); err != nil {
		t.Errorf("a Poor record blocked a restore: %v", err)
	}
	if _, err := f.home.UpdateBuiltin("bug-fix"); err != nil {
		t.Errorf("a Poor record blocked a built-in update: %v", err)
	}
	tk, err := f.tasks.CreateManual(ctx, f.env, "t", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.wf.Select(ctx, f.env, tk.Key, "my-flow"); err != nil {
		t.Errorf("a Poor record blocked starting a task: %v", err)
	}
	if err := f.wf.Approve(ctx, f.env, gateKey, "accept"); err != nil {
		t.Errorf("a Poor record blocked a stage approval: %v", err)
	}
}

// F1: stray files in the installed folder (Finder's .DS_Store, a note) do not
// stop an audit from being accepted. The install replaces the folder and the
// history keeps the old one, strays included.
func TestAcceptWithStrayFilesInTheWorkflowFolder(t *testing.T) {
	f := newFixture(t)
	f.installCustom(t, "my-flow")
	for _, name := range []string{".DS_Store", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(f.home.WorkflowsDir(), "my-flow", name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tk, err := f.au.Start(context.Background(), f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, tk.Key, "audit.yaml", auditYAML(75))
	writeDraft(t, filepath.Join(f.taskDir(tk.Key), "proposed"), "my-flow", "Be more careful, and say when done.", "one", "two")
	f.awaitAccept(t, tk.Key, "none")
	rv, err := f.wf.ReviewAudit(context.Background(), f.env, tk.Key)
	if err != nil || rv.Hash == "" || len(rv.Problems) != 0 {
		t.Fatalf("%+v %v", rv, err)
	}
	if _, err := f.approve(tk.Key); err != nil {
		t.Fatal(err)
	}
	inst, _ := f.home.Installed("my-flow")
	if inst.Version != "1.0.1" {
		t.Fatalf("not installed: %+v", inst.Index)
	}
	hist, err := f.home.HistoryVersion("my-flow", inst.Index[1].Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := hist.File("notes.txt"); !ok {
		t.Error("the history lost the stray file")
	}
}

// F1: a request without a valid base hash can't be accepted.
func TestAcceptNeedsTheBaseInTheRequest(t *testing.T) {
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.write(t, key, workflow.AuditRequestFile, "kind: custom\nworkflow: my-flow\n")
	f.awaitAccept(t, key, "none")
	rv, _ := f.wf.ReviewAudit(context.Background(), f.env, key)
	if rv.Hash != "" || !strings.Contains(strings.Join(rv.Problems, " "), "base hash") {
		t.Fatalf("%+v", rv)
	}
}

// F3: the base is part of the approved hash. After the proposal was installed
// (the retry state, where the stale check passes whatever the base is), a base
// that changes needs a new review.
func TestAcceptBaseIsPartOfTheApprovedHash(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.wf.WithAuditStore(&failOnce{AuditStore: f.home}) // the install commits, the record fails once
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	rv, _ := f.wf.ReviewAudit(ctx, f.env, key)
	if _, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash}); err == nil {
		t.Fatal("the first approval should fail at the record")
	}
	retry, _ := f.wf.ReviewAudit(ctx, f.env, key)
	if retry.Hash != rv.Hash || !retry.SameAsInstalled {
		t.Fatalf("the retry review must keep the hash: %q vs %q", retry.Hash, rv.Hash)
	}
	f.write(t, key, workflow.AuditRequestFile, "kind: custom\nworkflow: my-flow\nbase: sha256:"+strings.Repeat("1", 64)+"\n")
	changed, _ := f.wf.ReviewAudit(ctx, f.env, key)
	if changed.Hash == "" || changed.Hash == rv.Hash {
		t.Fatalf("a changed base must change the review hash: %q vs %q", changed.Hash, rv.Hash)
	}
	_, err := f.wf.ApproveStage(ctx, f.env, key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash})
	if !errors.Is(err, workflows.ErrHashMismatch) {
		t.Fatalf("approved with a hash from another base: %v", err)
	}
	if _, ok := f.record(t, "my-flow"); ok {
		t.Error("a record was stored")
	}
}

// F2: the change note is checked like any install's.
func TestAcceptChecksTheChangeNote(t *testing.T) {
	for name, note := range map[string]string{"long": strings.Repeat("n", 300), "control": "tuned\x07steps"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			key := f.startCustom(t, 75, true)
			f.awaitAccept(t, key, note)
			_, err := f.approve(key)
			if err == nil || !strings.Contains(err.Error(), "change note") {
				t.Fatalf("%v", err)
			}
			if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.0" {
				t.Error("something was installed")
			}
			if _, ok := f.record(t, "my-flow"); ok {
				t.Error("a record was stored")
			}
			if f.stage(t, key) == workflow.Approved {
				t.Error("approved")
			}
		})
	}
}
