package workflow

import (
	"strings"
	"testing"
)

func levels(m map[string]int) []AuditLevel {
	var out []AuditLevel
	for _, d := range AuditDimensions {
		out = append(out, AuditLevel{Dimension: d.ID, Level: m[d.ID], Reason: "r"})
	}
	return out
}

func validReport() AuditReport {
	return AuditReport{RubricVersion: AuditRubricVersion, Model: "unknown", Levels: levels(map[string]int{
		"goal": 100, "inputs": 75, "outputs": 75, "checkpoints": 50, "specificity": 50, "protocols": 100, "currency": 25, "safety": 100,
	})}
}

func TestAuditWeightsAndIDs(t *testing.T) { // R2.S1
	sum := 0
	seen := map[string]bool{}
	for _, d := range AuditDimensions {
		sum += d.Weight
		if !idPattern.MatchString(d.ID) || seen[d.ID] {
			t.Errorf("bad or repeated dimension id %q", d.ID)
		}
		seen[d.ID] = true
	}
	if sum != 100 || len(AuditDimensions) != 8 {
		t.Fatalf("weights sum to %d over %d dimensions", sum, len(AuditDimensions))
	}
}

func TestAuditScoreAndBands(t *testing.T) { // R3.S1, R3.S3
	r := validReport()
	if got := r.Score(); got != 70 {
		t.Fatalf("score = %d, want 70", got)
	}
	if Band(70) != BandNeedsWork || Band(r.LevelOf("goal")) != BandPass || Band(r.LevelOf("inputs")) != BandNeedsWork || Band(r.LevelOf("currency")) != BandPoor {
		t.Error("bands do not follow the thresholds")
	}
	for score, want := range map[int]string{100: BandPass, 90: BandPass, 89: BandAcceptable, 80: BandAcceptable, 79: BandNeedsWork, 40: BandNeedsWork, 39: BandPoor, 0: BandPoor} {
		if got := Band(score); got != want {
			t.Errorf("Band(%d) = %s, want %s", score, got, want)
		}
	}
	all := func(l int) AuditReport {
		m := map[string]int{}
		for _, d := range AuditDimensions {
			m[d.ID] = l
		}
		return AuditReport{Levels: levels(m)}
	}
	if all(0).Score() != 0 || all(100).Score() != 100 {
		t.Error("extremes are wrong")
	}
	// 25 on a weight-10 dimension and 0 elsewhere: 250/100 = 2.5 -> 3 (half up)
	r = AuditReport{Levels: levels(map[string]int{"inputs": 25})}
	if r.Score() != 3 {
		t.Errorf("half rounds up: got %d, want 3", r.Score())
	}
}

func TestAuditValidate(t *testing.T) { // R3.S4, R3.S5, R3.S6, R3.S8
	if p := validReport().Validate(); len(p) != 0 {
		t.Fatalf("valid report has problems: %v", p)
	}
	bad := map[string]func(*AuditReport){
		"version":  func(r *AuditReport) { r.RubricVersion = 2 },
		"model":    func(r *AuditReport) { r.Model = "" },
		"missing":  func(r *AuditReport) { r.Levels = r.Levels[1:] },
		"repeated": func(r *AuditReport) { r.Levels = append(r.Levels, r.Levels[0]) },
		"unknown":  func(r *AuditReport) { r.Levels[0].Dimension = "nope" },
		"level":    func(r *AuditReport) { r.Levels[0].Level = 60 },
		"severity": func(r *AuditReport) {
			r.Findings = []AuditFinding{{Rule: "X-1", Severity: "info", Message: "m", Dimension: "goal"}}
		},
		"rule": func(r *AuditReport) {
			r.Findings = []AuditFinding{{Rule: "", Severity: SeverityWarning, Message: "m", Dimension: "goal"}}
		},
		"dimension": func(r *AuditReport) {
			r.Findings = []AuditFinding{{Rule: "X", Severity: SeverityWarning, Message: "m", Dimension: "zz"}}
		},
		"long": func(r *AuditReport) {
			r.Findings = []AuditFinding{{Rule: "X", Severity: SeverityWarning, Message: strings.Repeat("a", 501), Dimension: "goal"}}
		},
		"many": func(r *AuditReport) {
			for i := 0; i <= MaxAuditFindings; i++ {
				r.Findings = append(r.Findings, AuditFinding{Rule: "X", Severity: SeverityWarning, Message: "m", Dimension: "goal"})
			}
		},
	}
	for name, mut := range bad {
		r := validReport()
		mut(&r)
		if len(r.Validate()) == 0 {
			t.Errorf("%s: no problem reported", name)
		}
	}
	r := validReport()
	r.Findings = []AuditFinding{{Rule: "OUT-1", Severity: SeverityError, Stage: "", Message: "m", Dimension: "outputs", Suggestion: "line1\nline2"}}
	if p := r.Validate(); len(p) != 0 {
		t.Errorf("finding with a multi-line suggestion rejected: %v", p)
	}
}

func TestAuditSanitized(t *testing.T) { // R3.S7
	r := validReport()
	r.Model = "m\x1b[31m"
	r.Levels[0].Reason = "a\nb"
	r.Findings = []AuditFinding{{Rule: "X", Severity: SeverityWarning, Stage: "s\u202e", Message: "x\ny", Dimension: "goal", Suggestion: "ok\nline\x1b[2J"}}
	s := r.Sanitized()
	all := s.Model + s.Levels[0].Reason + s.Findings[0].Stage + s.Findings[0].Message + s.Findings[0].Suggestion
	for _, bad := range []string{"\x1b", "\u202e"} {
		if strings.Contains(all, bad) {
			t.Errorf("sanitized text still has %q", bad)
		}
	}
	if strings.Contains(s.Levels[0].Reason, "\n") || strings.Contains(s.Findings[0].Message, "\n") {
		t.Error("one-line fields keep a newline")
	}
	if !strings.Contains(s.Findings[0].Suggestion, "\n") {
		t.Error("the suggestion lost its line break")
	}
}

func TestAuditDue(t *testing.T) { // R12.S1-S3
	rec := NewAuditRecord("a", AuditCustom, "2026-12-30T00:00:00Z", "sha256:x", validReport())
	if due, _ := AuditDue(rec, "sha256:x"); due {
		t.Error("fresh audit is due")
	}
	if due, why := AuditDue(rec, "sha256:y"); !due || !strings.Contains(why, "changed") {
		t.Errorf("changed content: due=%v why=%q", due, why)
	}
	rec.RubricVersion = AuditRubricVersion + 1
	if due, why := AuditDue(rec, "sha256:x"); !due || !strings.Contains(why, "rubric v") {
		t.Errorf("old rubric: due=%v why=%q", due, why)
	}
}

const testBase = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

func TestAuditRequestRoundTrip(t *testing.T) { // R7.S3
	want := AuditRequest{Kind: AuditBuiltin, Workflow: "bug-fix", Base: testBase, Mode: AuditModeRescore}
	s, err := want.Render()
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseAuditRequest(s)
	if err != nil || got != want {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	for _, r := range []AuditRequest{
		{AuditCustom, CreatorID, testBase, AuditModeAudit}, {AuditCustom, AuditorID, testBase, AuditModeAudit}, {AuditCustom, "a\nb", testBase, AuditModeAudit},
		{"x", "ok", testBase, AuditModeAudit}, {AuditCustom, "", testBase, AuditModeAudit}, {AuditCustom, "ok", "", AuditModeAudit}, {AuditCustom, "ok", "sha256:zz", AuditModeAudit},
		{AuditCustom, "ok", testBase, ""}, {AuditCustom, "ok", testBase, "auto"},
	} {
		if _, err := r.Render(); err == nil {
			t.Errorf("%+v rendered", r)
		}
	}
	if _, err := ParseAuditRequest("kind: custom\nworkflow: ../x\nbase: " + testBase); err == nil {
		t.Error("unsafe id parsed")
	}
	// no mode line means a normal audit
	got, err = ParseAuditRequest("kind: custom\nworkflow: my-flow\nbase: " + testBase)
	if err != nil || got.Mode != AuditModeAudit {
		t.Errorf("default mode: %+v %v", got, err)
	}
}

// An extra line can't retarget the audit: a repeated key is refused.
func TestAuditRequestRejectsRepeatedKeys(t *testing.T) {
	s, _ := AuditRequest{Kind: AuditCustom, Workflow: "my-flow", Base: testBase, Mode: AuditModeAudit}.Render()
	for _, extra := range []string{"mode: rescore", "kind: builtin", "workflow: evil", "base: " + testBase} {
		if _, err := ParseAuditRequest(s + extra + "\n"); err == nil || !strings.Contains(err.Error(), "repeats") {
			t.Errorf("%q: %v", extra, err)
		}
	}
	// unknown lines are still ignored
	if _, err := ParseAuditRequest(s + "action: create\nnote: x\n"); err != nil {
		t.Errorf("an unknown line was refused: %v", err)
	}
}

func TestAuditTablesAreRanked(t *testing.T) {
	r := validReport() // goal 100, inputs 75, outputs 75, checkpoints 50, specificity 50, protocols 100, currency 25, safety 100
	rows := r.DimensionRows()
	if len(rows) != 8 || rows[0].ID != "currency" || rows[0].Band != BandPoor {
		t.Fatalf("worst first: %+v", rows[:2])
	}
	// equal levels: the heavier dimension first (specificity 20 before checkpoints 15)
	if rows[1].ID != "specificity" || rows[2].ID != "checkpoints" {
		t.Errorf("ties by weight: %s, %s", rows[1].ID, rows[2].ID)
	}
	if last := rows[len(rows)-1]; last.Level != 100 {
		t.Errorf("best last: %+v", last)
	}
	r.Findings = []AuditFinding{
		{Rule: "B", Severity: SeverityWarning, Message: "w low", Dimension: "inputs"},
		{Rule: "A", Severity: SeverityWarning, Message: "w heavy", Dimension: "specificity"},
		{Rule: "C", Severity: SeverityError, Message: "e low", Dimension: "safety"},
		{Rule: "D", Severity: SeverityError, Message: "e heavy", Dimension: "goal"},
	}
	got := ""
	for _, f := range r.RankedFindings() {
		got += f.Rule
	}
	if got != "DCAB" { // errors first, heavier dimension first
		t.Errorf("ranking %q, want DCAB", got)
	}
	if r.Findings[0].Rule != "B" {
		t.Error("ranking changed the report's own order")
	}
}

func TestBandGlyphs(t *testing.T) {
	want := map[string]string{BandPass: "✓", BandAcceptable: "◐", BandNeedsWork: "▲", BandPoor: "✗"}
	for band, g := range want {
		if BandGlyph(band) != g {
			t.Errorf("%s: %s", band, BandGlyph(band))
		}
	}
	if SeverityGlyph(SeverityError) != "✗" || SeverityGlyph(SeverityWarning) != "▲" {
		t.Error("severity glyphs")
	}
}

func TestPlainSummary(t *testing.T) {
	r := validReport()
	r.Model = "some-model"
	r.Findings = []AuditFinding{{Rule: "CUR-1", Severity: SeverityError, Stage: "spec", Message: "shouting", Dimension: "currency", Suggestion: "say it plainly\nsecond line"}}
	out := r.Sanitized().PlainSummary()
	for _, want := range []string{
		"Score: 70 · ▲ Needs work", "computed by Grimoire", "Model reported: some-model", "Dimensions, worst first",
		"✗ Poor", "currency", "weight 10", "Findings, most important first (1: 1 error, 0 warning)", "✗ error", "CUR-1", "spec · currency", "shouting", "→ say it plainly",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "second line") {
		t.Error("only the first line of a suggestion is shown")
	}
	if strings.Index(out, "currency") > strings.Index(out, "goal") {
		t.Error("worst dimension is not first")
	}
	if !strings.Contains(AuditReport{RubricVersion: 1, Model: "m"}.PlainSummary(), "  none\n") {
		t.Error("no findings should say none")
	}
}
