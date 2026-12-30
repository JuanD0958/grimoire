package auditor_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/auditor"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// rescoreTask installs my-flow, starts a re-score of it and writes everything
// the session writes, except accept.md.
func (f *fixture) rescoreTask(t *testing.T, level int) string {
	t.Helper()
	f.installCustom(t, "my-flow")
	tk, err := f.au.Rescore(context.Background(), f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, tk.Key, "scope.md", "# Scope\n")
	f.write(t, tk.Key, "assessment.md", "# Assessment\n")
	f.write(t, tk.Key, "audit.yaml", auditYAML(level))
	f.write(t, tk.Key, "audit.md", "# Audit\n")
	return tk.Key
}

func (f *fixture) scan(t *testing.T, key string) []string {
	t.Helper()
	ch, err := f.wf.ScanArtifacts(context.Background(), f.env, key)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

// R-rescore: the task is a re-score, titled as one, with the mode in its request.
func TestRescoreStart(t *testing.T) {
	f := newFixture(t)
	f.installCustom(t, "my-flow")
	tk, err := f.au.Rescore(context.Background(), f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	if tk.Title != auditor.RescoreTitlePrefix+"my-flow" {
		t.Errorf("title %q", tk.Title)
	}
	req, err := workflow.ParseAuditRequest(readFile(t, filepath.Join(f.taskDir(tk.Key), workflow.AuditRequestFile)))
	if err != nil || req.Mode != workflow.AuditModeRescore || req.Kind != workflow.AuditCustom {
		t.Fatalf("%+v %v", req, err)
	}
}

// The score is stored by Grimoire as soon as accept.md exists: no checkpoint, no
// approval, nothing installed, and the record says it was not reviewed.
func TestRescoreIsStoredAutomatically(t *testing.T) {
	f := newFixture(t)
	key := f.rescoreTask(t, 75)
	f.scan(t, key)
	if _, ok := f.record(t, "my-flow"); ok {
		t.Fatal("stored before accept.md was written")
	}
	f.write(t, key, "accept.md", "# Accept\n\nre-score, nothing to approve\n")
	f.scan(t, key)
	rec, ok := f.record(t, "my-flow")
	if !ok || rec.Total != 75 || !rec.Unreviewed || rec.Previous != nil {
		t.Fatalf("record %+v ok=%v", rec, ok)
	}
	if f.stage(t, key) != workflow.Approved {
		t.Errorf("state %s", f.stage(t, key))
	}
	if inst, _ := f.home.Installed("my-flow"); inst.Version != "1.0.0" || len(inst.Index) != 1 {
		t.Errorf("a re-score installed something: %+v", inst.Index)
	}
	f.scan(t, key) // scanning again changes nothing
	if again, _ := f.record(t, "my-flow"); again.Date != rec.Date || again.Total != rec.Total {
		t.Errorf("stored twice: %+v", again)
	}
}

// The previous score is kept next to the new one.
func TestRescoreKeepsThePreviousScore(t *testing.T) {
	f := newFixture(t)
	f.installCustom(t, "my-flow")
	first, err := f.au.Start(context.Background(), f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, first.Key, "audit.yaml", auditYAML(50))
	f.awaitAccept(t, first.Key, "none")
	if _, err := f.approve(first.Key); err != nil {
		t.Fatal(err)
	}
	second, err := f.au.Rescore(context.Background(), f.env, "my-flow")
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, second.Key, "audit.yaml", auditYAML(100))
	f.write(t, second.Key, "audit.md", "# Audit\n")
	f.write(t, second.Key, "accept.md", "# Accept\n")
	f.scan(t, second.Key)
	rec, ok := f.record(t, "my-flow")
	if !ok || rec.Total != 100 || rec.Previous == nil || *rec.Previous != 50 || !rec.Unreviewed {
		t.Fatalf("record %+v ok=%v", rec, ok)
	}
}

// An invalid audit.yaml, a proposal or a changed workflow keep a re-score from
// being stored; the stage stays awaiting approval.
func TestRescoreGuards(t *testing.T) {
	cases := map[string]func(f *fixture, key string){
		"invalid audit.yaml": func(f *fixture, key string) {
			f.write(t0, key, "audit.yaml", strings.Replace(auditYAML(75), "rubric_version: 1", "rubric_version: 9", 1))
		},
		"a proposal": func(f *fixture, key string) {
			writeDraft(t0, filepath.Join(f.taskDir(key), "proposed"), "my-flow", "Changed.", "one", "two")
		},
		"the workflow changed": func(f *fixture, key string) {
			dir := filepath.Join(t0.TempDir(), "draft")
			writeDraft(t0, dir, "my-flow", "Edited meanwhile.", "one", "two")
			if _, err := f.wf.Install(context.Background(), workflows.InstallRequest{DraftDir: dir, ID: "my-flow"}); err != nil {
				t0.Fatal(err)
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			t0 = t
			f := newFixture(t)
			key := f.rescoreTask(t, 75)
			mutate(f, key)
			f.write(t, key, "accept.md", "# Accept\n")
			f.scan(t, key)
			if _, ok := f.record(t, "my-flow"); ok {
				t.Error("a record was stored")
			}
			if f.stage(t, key) == workflow.Approved {
				t.Error("approved")
			}
		})
	}
}

var t0 *testing.T // set per case so the mutators can use the helpers

// An ordinary audit is never stored without its approval, whatever is scanned.
func TestAuditModeIsNeverAutoStored(t *testing.T) {
	f := newFixture(t)
	key := f.startCustom(t, 75, false)
	f.awaitAccept(t, key, "none") // scans: accept.md exists
	if f.stage(t, key) == workflow.Approved {
		t.Fatal("approved by a scan")
	}
	if _, ok := f.record(t, "my-flow"); ok {
		t.Fatal("a record was stored by a scan")
	}
	_, err := f.wf.ApproveStage(context.Background(), f.env, key, "accept", workflows.ApproveOptions{Auto: true})
	if !errors.Is(err, workflows.ErrAuditNotReviewed) {
		t.Errorf("Auto approval of an audit: %v", err)
	}
	if _, ok := f.record(t, "my-flow"); ok {
		t.Error("a record was stored")
	}
}

// The approval of an audit that installed an edit offers a re-score of that workflow.
func TestAcceptOffersARescoreOnlyAfterAnInstall(t *testing.T) {
	f := newFixture(t)
	key := f.startCustom(t, 75, true)
	f.awaitAccept(t, key, "none")
	res, err := f.approve(key)
	if err != nil || res.OfferRescore != "my-flow" {
		t.Fatalf("%+v %v", res, err)
	}
	f2 := newFixture(t)
	key = f2.startCustom(t, 75, false)
	f2.awaitAccept(t, key, "none")
	res, err = f2.approve(key)
	if err != nil || res.OfferRescore != "" {
		t.Fatalf("record only must not offer: %+v %v", res, err)
	}
}
