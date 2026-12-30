package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func auditYAMLFile(t *testing.T, extra string, skip string) string {
	t.Helper()
	var b strings.Builder
	b.WriteString("rubric_version: 1\nmodel: some-model\nlevels:\n")
	for i, d := range workflow.AuditDimensions {
		if d.ID == skip {
			continue
		}
		lv := []int{100, 75, 50, 25}[i%4]
		fmt.Fprintf(&b, "  - { dimension: %s, level: %d, reason: \"stages/one/instructions.md\" }\n", d.ID, lv)
	}
	b.WriteString("findings:\n  - { rule: SPEC-1, severity: warning, stage: one, message: \"vague step\", dimension: specificity, suggestion: \"say what done means\" }\n")
	b.WriteString(extra)
	p := filepath.Join(t.TempDir(), "audit.yaml")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func auditShow(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(append([]string{"workflow", "audit-show"}, args...), strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestAuditShowPrintsTheTable(t *testing.T) {
	code, out, errs := auditShow(t, auditYAMLFile(t, "", ""))
	if code != 0 || errs != "" {
		t.Fatalf("code=%d err=%q out=%s", code, errs, out)
	}
	for _, want := range []string{"Score: ", "computed by Grimoire", "Dimensions, worst first", "✗ Poor", "Findings, most important first (1: 0 error, 1 warning)", "SPEC-1", "→ say what done means"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestAuditShowReportsProblems(t *testing.T) {
	code, out, _ := auditShow(t, auditYAMLFile(t, "", "safety"))
	if code != 1 || !strings.HasPrefix(out, "problem: dimension \"safety\" is not rated") || !strings.Contains(out, "Score: ") {
		t.Errorf("missing dimension: code=%d\n%s", code, out)
	}
	code, out, _ = auditShow(t, auditYAMLFile(t, "score: 100\n", ""))
	if code != 1 || !strings.Contains(out, "problem:") || strings.Contains(out, "Score: ") {
		t.Errorf("a score field must be refused by the schema: code=%d\n%s", code, out)
	}
}

func TestAuditShowUsageAndBadFiles(t *testing.T) {
	for _, args := range [][]string{nil, {"--json"}, {"a", "b"}} {
		if code, _, errs := auditShow(t, args...); code != 2 || !strings.Contains(errs, "usage:") {
			t.Errorf("%v: code=%d err=%q", args, code, errs)
		}
	}
	if code, _, errs := auditShow(t, filepath.Join(t.TempDir(), "missing.yaml")); code != 2 || !strings.Contains(errs, "not a readable audit file") {
		t.Errorf("missing file: code=%d err=%q", code, errs)
	}
}
