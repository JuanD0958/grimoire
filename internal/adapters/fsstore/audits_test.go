package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

const goodAudit = `rubric_version: 1
model: some-model
levels:
  - { dimension: goal, level: 100, reason: "clear" }
  - { dimension: inputs, level: 75, reason: "ok" }
  - { dimension: outputs, level: 75, reason: "ok" }
  - { dimension: checkpoints, level: 50, reason: "ok" }
  - { dimension: specificity, level: 50, reason: "ok" }
  - { dimension: protocols, level: 100, reason: "ok" }
  - { dimension: currency, level: 25, reason: "ok" }
  - { dimension: safety, level: 100, reason: "ok" }
findings:
  - rule: CUR-1
    severity: warning
    message: "uses shouting"
    dimension: currency
    suggestion: "line one\nline two"
`

// R3.S2: the session's file has no score or band.
func TestParseAudit(t *testing.T) {
	h := initHome(t)
	r, err := h.ParseAudit([]byte(goodAudit))
	if err != nil || len(r.Levels) != 8 || len(r.Findings) != 1 || r.Score() != 70 {
		t.Fatalf("%+v %v", r, err)
	}
	if p := r.Validate(); len(p) != 0 {
		t.Errorf("problems %v", p)
	}
	for name, bad := range map[string]string{
		"score":    goodAudit + "score: 100\n",
		"band":     goodAudit + "band: Pass\n",
		"level":    strings.Replace(goodAudit, "level: 100, reason: \"clear\"", "level: 60, reason: \"clear\"", 1),
		"severity": strings.Replace(goodAudit, "severity: warning", "severity: info", 1),
		"unknown":  goodAudit + "extra: 1\n",
		"notyaml":  "levels: [",
	} {
		if _, err := h.ParseAudit([]byte(bad)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if _, err := h.ParseAudit([]byte(strings.Repeat("#", workflow.MaxAuditFileBytes+1))); err == nil {
		t.Error("oversized file accepted (R3.S8)")
	}
}

func testRecord(t *testing.T, h *Home, id, hash string) workflow.AuditRecord {
	t.Helper()
	r, err := h.ParseAudit([]byte(goodAudit))
	if err != nil {
		t.Fatal(err)
	}
	return workflow.NewAuditRecord(id, workflow.AuditCustom, "2026-12-30T10:00:00Z", hash, r)
}

const hashA = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
const hashB = "sha256:1111111111111111111111111111111111111111111111111111111111111111"

// R11.S1, R11.S3: stored and read back; replaced in full.
func TestAuditRecordRoundTripAndReplace(t *testing.T) {
	h := initHome(t)
	rec := testRecord(t, h, "my-flow", hashA)
	if err := h.WriteAudit(rec); err != nil {
		t.Fatal(err)
	}
	got, ok, err := h.ReadAudit("my-flow")
	if err != nil || !ok || got.Total != 70 || got.Hash != hashA || len(got.Levels) != 8 || got.Findings[0].Suggestion != "line one\nline two" {
		t.Fatalf("%+v %v %v", got, ok, err)
	}
	raw, _ := os.ReadFile(filepath.Join(h.AuditsDir(), "my-flow.yaml"))
	if !strings.Contains(string(raw), "band: Needs work") {
		t.Errorf("bands are not stored:\n%s", raw)
	}
	rec2 := testRecord(t, h, "my-flow", hashB)
	rec2.Total = 12
	if err := h.WriteAudit(rec2); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := h.ReadAudit("my-flow"); got.Hash != hashB || got.Total != 12 {
		t.Errorf("not replaced: %+v", got)
	}
	if entries, _ := os.ReadDir(h.AuditsDir()); len(entries) != 1 {
		t.Errorf("stray files: %v", entries) // atomic write leaves no temp file
	}
}

// R11.S4: a record changes nothing about the workflow folder.
func TestAuditRecordLeavesTheWorkflowFolderAlone(t *testing.T) {
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), "bug-fix")
	before := snapshotTree(t, dir)
	if err := h.WriteAudit(testRecord(t, h, "bug-fix", hashA)); err != nil {
		t.Fatal(err)
	}
	if after := snapshotTree(t, dir); len(after) != len(before) {
		t.Error("the workflow folder changed")
	}
	for k, v := range before {
		if snapshotTree(t, dir)[k] != v {
			t.Errorf("%s changed", k)
		}
	}
}

// R11.S5: a corrupt, oversized, symlinked or foreign record is "no record".
func TestCorruptAuditRecordsAreIgnored(t *testing.T) {
	h := initHome(t)
	if err := h.WriteAudit(testRecord(t, h, "a-flow", hashA)); err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(filepath.Join(h.AuditsDir(), "a-flow.yaml"))
	put := func(id string, data []byte) {
		if err := os.WriteFile(filepath.Join(h.AuditsDir(), id+".yaml"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("bad", []byte("id: bad\nnonsense: [\n"))
	put("big", append(good, []byte(strings.Repeat("# x\n", workflow.MaxAuditFileBytes/4))...))
	put("other", good) // names a-flow, not other
	if err := os.Symlink(filepath.Join(h.AuditsDir(), "a-flow.yaml"), filepath.Join(h.AuditsDir(), "linked.yaml")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"bad", "big", "other", "linked", "missing"} {
		if _, ok, err := h.ReadAudit(id); ok || err != nil {
			t.Errorf("%s: ok=%v err=%v", id, ok, err)
		}
	}
	// the next approved audit overwrites a bad file
	if err := h.WriteAudit(testRecord(t, h, "bad", hashB)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := h.ReadAudit("bad"); !ok {
		t.Error("a bad record was not replaced")
	}
}

// R11.S6, R11.S7: records live under the home only, and ids are checked.
func TestAuditRecordPathIsConfined(t *testing.T) {
	h := initHome(t)
	rec := testRecord(t, h, "ok-id", hashA)
	rec.ID = "../escape"
	if err := h.WriteAudit(rec); err == nil {
		t.Error("an unsafe id was written")
	}
	if _, _, err := h.ReadAudit("../escape"); err == nil {
		t.Error("an unsafe id was read")
	}
	if !strings.HasPrefix(h.AuditsDir(), h.Root) {
		t.Error("audits are outside the home")
	}
}
