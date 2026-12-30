package workflow

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// AuditRequestFile is the hint file Grimoire writes into an audit task's
// folder (docs/architecture/workflow-audit.md).
const AuditRequestFile = "audit-request.md"

// AuditAcceptStage is the auditor stage whose approval stores the record and
// installs the proposed edit.
const AuditAcceptStage = "accept"

// AuditRubricVersion is the version of the rubric in this release. It must
// equal the version stated in assets/protected/_protocols/audit-rubric.md.
const AuditRubricVersion = 1

// Limits of an audit's output.
const (
	MaxAuditFindings   = 200
	MaxAuditMessage    = 500
	MaxAuditModelRunes = 100
	MaxAuditFileBytes  = 256 << 10
)

// Audit kinds: the target is a custom workflow or a seeded built-in.
const (
	AuditCustom  = "custom"
	AuditBuiltin = "builtin"
)

// Band names (the same for the total and for each dimension).
const (
	BandPass       = "Pass"
	BandAcceptable = "Acceptable"
	BandNeedsWork  = "Needs work"
	BandPoor       = "Poor"
)

// AuditDimension is one rubric dimension.
type AuditDimension struct {
	ID     string
	Name   string
	Weight int
}

// AuditDimensions are the rubric dimensions in report order; the weights sum
// to 100.
var AuditDimensions = []AuditDimension{
	{"goal", "Goal and scope clarity", 15},
	{"inputs", "Inputs", 10},
	{"outputs", "Outputs and artifacts", 10},
	{"checkpoints", "Checkpoints and approvals", 15},
	{"specificity", "Instruction specificity", 20},
	{"protocols", "Protocol use", 10},
	{"currency", "Runtime and model currency", 10},
	{"safety", "Safety boundaries", 10},
}

// AuditLevels are the anchored levels a dimension can get.
var AuditLevels = []int{0, 25, 50, 75, 100}

// Band names a score (0 to 100).
func Band(score int) string {
	switch {
	case score >= 90:
		return BandPass
	case score >= 80:
		return BandAcceptable
	case score >= 40:
		return BandNeedsWork
	}
	return BandPoor
}

// AuditLevel is the level the session gave one dimension.
type AuditLevel struct {
	Dimension string
	Level     int
	Reason    string
}

// AuditFinding is a lint-style finding plus the rubric dimension and an
// optional suggested rewrite.
type AuditFinding struct {
	Rule       string
	Severity   Severity
	Stage      string
	Message    string
	Dimension  string
	Suggestion string
}

// AuditReport is the content of audit.yaml: what the session reports. It
// carries no score: Score and Band are computed here.
type AuditReport struct {
	RubricVersion int
	Model         string
	Levels        []AuditLevel
	Findings      []AuditFinding
}

var auditRuleID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,39}$`)

// Validate returns why the report can't be accepted (empty when it can).
func (r AuditReport) Validate() []string {
	var out []string
	if r.RubricVersion != AuditRubricVersion {
		out = append(out, fmt.Sprintf("audit.yaml uses rubric version %d but this release's rubric is version %d", r.RubricVersion, AuditRubricVersion))
	}
	if n := utf8.RuneCountInString(r.Model); n < 1 || n > MaxAuditModelRunes {
		out = append(out, fmt.Sprintf("the reported model must be 1 to %d characters (use \"unknown\" if you can't tell)", MaxAuditModelRunes))
	}
	seen := map[string]bool{}
	for _, l := range r.Levels {
		switch {
		case !slices.ContainsFunc(AuditDimensions, func(d AuditDimension) bool { return d.ID == l.Dimension }):
			out = append(out, fmt.Sprintf("unknown dimension %q", l.Dimension))
		case seen[l.Dimension]:
			out = append(out, fmt.Sprintf("dimension %q is rated twice", l.Dimension))
		case !slices.Contains(AuditLevels, l.Level):
			out = append(out, fmt.Sprintf("dimension %q has level %d; the levels are 0, 25, 50, 75 and 100", l.Dimension, l.Level))
		}
		seen[l.Dimension] = true
	}
	for _, d := range AuditDimensions {
		if !seen[d.ID] {
			out = append(out, fmt.Sprintf("dimension %q is not rated", d.ID))
		}
	}
	if len(r.Findings) > MaxAuditFindings {
		out = append(out, fmt.Sprintf("%d findings; the limit is %d", len(r.Findings), MaxAuditFindings))
	}
	for i, f := range r.Findings {
		switch {
		case !auditRuleID.MatchString(f.Rule):
			out = append(out, fmt.Sprintf("finding %d: the rule id is empty or not a short identifier", i+1))
		case f.Severity != SeverityError && f.Severity != SeverityWarning:
			out = append(out, fmt.Sprintf("finding %d: severity must be error or warning", i+1))
		case f.Message == "" || utf8.RuneCountInString(f.Message) > MaxAuditMessage:
			out = append(out, fmt.Sprintf("finding %d: the message must be 1 to %d characters", i+1, MaxAuditMessage))
		case !slices.ContainsFunc(AuditDimensions, func(d AuditDimension) bool { return d.ID == f.Dimension }):
			out = append(out, fmt.Sprintf("finding %d: unknown dimension %q", i+1, SafeText(f.Dimension)))
		}
	}
	return out
}

// Score is the weighted total of the levels, rounded half up. A dimension
// that is not rated counts as 0.
func (r AuditReport) Score() int {
	sum := 0
	for _, d := range AuditDimensions {
		for _, l := range r.Levels {
			if l.Dimension == d.ID {
				sum += d.Weight * l.Level
				break
			}
		}
	}
	return (sum + 50) / 100
}

// LevelOf returns the level of a dimension (0 when not rated).
func (r AuditReport) LevelOf(dim string) int {
	for _, l := range r.Levels {
		if l.Dimension == dim {
			return l.Level
		}
	}
	return 0
}

// Sanitized returns a copy whose free text is escaped (see SafeText), for
// anything shown to the developer or stored. Suggestions keep their line
// breaks.
func (r AuditReport) Sanitized() AuditReport {
	out := AuditReport{RubricVersion: r.RubricVersion, Model: SafeText(r.Model)}
	for _, l := range r.Levels {
		out.Levels = append(out.Levels, AuditLevel{Dimension: SafeText(l.Dimension), Level: l.Level, Reason: SafeText(l.Reason)})
	}
	for _, f := range r.Findings {
		out.Findings = append(out.Findings, AuditFinding{
			Rule: SafeText(f.Rule), Severity: f.Severity, Stage: SafeText(f.Stage), Message: SafeText(f.Message),
			Dimension: SafeText(f.Dimension), Suggestion: safeMultiline(f.Suggestion),
		})
	}
	return out
}

func safeMultiline(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i, l := range lines {
		lines[i] = SafeText(l)
	}
	return strings.Join(lines, "\n")
}

// AuditRecord is what Grimoire stores per workflow after an approved audit.
type AuditRecord struct {
	ID            string
	Kind          string
	RubricVersion int
	Model         string
	Date          string // RFC 3339, UTC
	Hash          string // content hash of the audited workflow
	Total         int
	Levels        []AuditLevel
	Findings      []AuditFinding
	// Unreviewed says the developer did not review this audit: a re-score
	// stored by Grimoire without a checkpoint or an approval.
	Unreviewed bool
	// Previous is the total of the record this one replaced, when there was one.
	Previous *int
}

// NewAuditRecord builds the record of an accepted report.
func NewAuditRecord(id, kind, date, hash string, r AuditReport) AuditRecord {
	r = r.Sanitized()
	return AuditRecord{
		ID: id, Kind: kind, RubricVersion: r.RubricVersion, Model: r.Model, Date: date, Hash: hash,
		Total: r.Score(), Levels: r.Levels, Findings: r.Findings,
	}
}

// AuditDue says whether a re-audit is due for a workflow whose current
// content hash is hash: when the record's rubric version differs from this
// release's, or the content changed since the audit. why is a plain
// sentence for the detail pane.
func AuditDue(rec AuditRecord, hash string) (due bool, why string) {
	switch {
	case rec.RubricVersion != AuditRubricVersion:
		return true, fmt.Sprintf("audited against rubric v%d; the current rubric is v%d", rec.RubricVersion, AuditRubricVersion)
	case rec.Hash != hash:
		return true, "the workflow changed since it was audited"
	}
	return false, ""
}

// Audit modes. An audit has a human checkpoint and an approval; a re-score
// only scores the installed workflow (nothing is proposed or installed), runs
// without a checkpoint and is stored by Grimoire when the report is done.
const (
	AuditModeAudit   = "audit"
	AuditModeRescore = "rescore"
)

// AuditRequest is the content of audit-request.md. Base is the content hash
// of the installed workflow when the audit started: the audit is of that
// content, and approving checks the workflow still has it.
type AuditRequest struct {
	Kind     string
	Workflow string
	Base     string
	Mode     string // AuditModeAudit or AuditModeRescore
}

var auditBase = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Validate checks that the request can be rendered safely.
func (r AuditRequest) Validate() error {
	if r.Kind != AuditCustom && r.Kind != AuditBuiltin {
		return fmt.Errorf("unknown audit kind %q", r.Kind)
	}
	if !ValidID(r.Workflow) || IsProtected(r.Workflow) {
		return fmt.Errorf("workflow id %q can't be audited", r.Workflow)
	}
	if !auditBase.MatchString(r.Base) {
		return fmt.Errorf("the audit request has no valid base hash")
	}
	if r.Mode != AuditModeAudit && r.Mode != AuditModeRescore {
		return fmt.Errorf("unknown audit mode %q", r.Mode)
	}
	return nil
}

// Render returns the file content. It fails when Validate does.
func (r AuditRequest) Render() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Audit request\n\nWritten by Grimoire. The auditor confirms it with the developer.\n\n")
	fmt.Fprintf(&b, "mode: %s\nkind: %s\nworkflow: %s\nbase: %s\n", r.Mode, r.Kind, r.Workflow, r.Base)
	return b.String(), nil
}

// ParseAuditRequest reads a hint file. Only `mode:`, `kind:`, `workflow:` and
// `base:` lines count, each at most once (no `mode:` means audit); anything
// else is ignored. The result is validated.
func ParseAuditRequest(content string) (AuditRequest, error) {
	r := AuditRequest{Mode: AuditModeAudit}
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		switch k {
		case "mode", "kind", "workflow", "base":
			if seen[k] {
				return AuditRequest{}, fmt.Errorf("the audit request repeats %q", k)
			}
			seen[k] = true
		}
		switch k {
		case "mode":
			r.Mode = strings.TrimSpace(v)
		case "kind":
			r.Kind = strings.TrimSpace(v)
		case "workflow":
			r.Workflow = strings.TrimSpace(v)
		case "base":
			r.Base = strings.TrimSpace(v)
		}
	}
	if err := r.Validate(); err != nil {
		return AuditRequest{}, err
	}
	return r, nil
}

// AuditTarget is what the auditor stages for a session: the installed
// workflow with its shared protocols and, for a custom workflow, its history
// index.
type AuditTarget struct {
	ID        string
	Kind      string // AuditCustom or AuditBuiltin
	Base      string // content hash of the installed workflow
	Snapshot  Snapshot
	Protocols []Protocol
	Index     []HistoryEntry
}

// HistoryIndexYAML renders a history index the way the installed one is
// written (newest first); an empty history is an empty list.
func HistoryIndexYAML(entries []HistoryEntry) string {
	if len(entries) == 0 {
		return "versions: []\n"
	}
	var b strings.Builder
	b.WriteString("versions:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  - version: %s\n    date: %s\n    hash: %s\n    note: %s\n",
			strconv.Quote(e.Version), strconv.Quote(e.Date), strconv.Quote(e.Hash), strconv.Quote(e.Note))
	}
	return b.String()
}

// BandGlyph is the one-character mark of a band: ✓ Pass, ◐ Acceptable,
// ▲ Needs work, ✗ Poor. It is the same in the terminal UI and in the text the
// agent shows, and does not depend on colour.
func BandGlyph(band string) string {
	switch band {
	case BandPass:
		return "✓"
	case BandAcceptable:
		return "◐"
	case BandNeedsWork:
		return "▲"
	}
	return "✗"
}

// SeverityGlyph is the mark of a finding's severity.
func SeverityGlyph(sev Severity) string {
	if sev == SeverityError {
		return "✗"
	}
	return "▲"
}

// AuditDimensionRow is one dimension of a report as a table row.
type AuditDimensionRow struct {
	ID     string
	Name   string
	Weight int
	Level  int
	Band   string
	Reason string
}

// DimensionRows lists the dimensions worst first: lowest level, then highest
// weight (what costs the most score), then rubric order.
func (r AuditReport) DimensionRows() []AuditDimensionRow {
	var rows []AuditDimensionRow
	for _, d := range AuditDimensions {
		reason := ""
		for _, l := range r.Levels {
			if l.Dimension == d.ID {
				reason = l.Reason
				break
			}
		}
		lv := r.LevelOf(d.ID)
		rows = append(rows, AuditDimensionRow{ID: d.ID, Name: d.Name, Weight: d.Weight, Level: lv, Band: Band(lv), Reason: reason})
	}
	slices.SortStableFunc(rows, func(a, b AuditDimensionRow) int {
		if a.Level != b.Level {
			return a.Level - b.Level
		}
		return b.Weight - a.Weight
	})
	return rows
}

// RankedFindings lists the findings by severity (errors first), then by the
// weight of their dimension (heaviest first), then by rule id and message.
func (r AuditReport) RankedFindings() []AuditFinding {
	weight := func(dim string) int {
		for _, d := range AuditDimensions {
			if d.ID == dim {
				return d.Weight
			}
		}
		return 0
	}
	out := slices.Clone(r.Findings)
	slices.SortStableFunc(out, func(a, b AuditFinding) int {
		switch {
		case a.Severity != b.Severity:
			if a.Severity == SeverityError {
				return -1
			}
			return 1
		case weight(a.Dimension) != weight(b.Dimension):
			return weight(b.Dimension) - weight(a.Dimension)
		case a.Rule != b.Rule:
			return strings.Compare(a.Rule, b.Rule)
		}
		return strings.Compare(a.Message, b.Message)
	})
	return out
}

// Report is the record's levels and findings as a report, so the same
// ordering and tables serve a stored audit.
func (r AuditRecord) Report() AuditReport {
	return AuditReport{RubricVersion: r.RubricVersion, Model: r.Model, Levels: r.Levels, Findings: r.Findings}
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	rs := []rune(s)
	return string(rs[:max(n-1, 0)]) + "…"
}

// PlainSummary is the audit as plain text: the score Grimoire computes, the
// dimensions worst first and the findings ranked, marked with glyphs and band
// words only (no colour). It is what `grimoire workflow audit-show` prints, so
// the agent can show the developer exactly what Grimoire will compute. The
// report should be Sanitized first.
func (r AuditReport) PlainSummary() string {
	var b strings.Builder
	total := r.Score()
	fmt.Fprintf(&b, "Score: %d · %s %s   (computed by Grimoire from the levels, rubric v%d)\n", total, BandGlyph(Band(total)), Band(total), r.RubricVersion)
	fmt.Fprintf(&b, "Model reported: %s\n\nDimensions, worst first\n", r.Model)
	for _, d := range r.DimensionRows() {
		fmt.Fprintf(&b, "  %s %-10s  %-11s  %3d  weight %-2d  %s\n", BandGlyph(d.Band), d.Band, d.ID, d.Level, d.Weight, cut(d.Reason, 72))
	}
	errs := 0
	for _, f := range r.Findings {
		if f.Severity == SeverityError {
			errs++
		}
	}
	fmt.Fprintf(&b, "\nFindings, most important first (%d: %d error, %d warning)\n", len(r.Findings), errs, len(r.Findings)-errs)
	if len(r.Findings) == 0 {
		b.WriteString("  none\n")
	}
	for _, f := range r.RankedFindings() {
		where := f.Dimension
		if f.Stage != "" {
			where = f.Stage + " · " + f.Dimension
		}
		fmt.Fprintf(&b, "  %s %-7s %-10s %-24s %s\n", SeverityGlyph(f.Severity), f.Severity, f.Rule, cut(where, 24), cut(f.Message, 80))
		if f.Suggestion != "" {
			first, _, _ := strings.Cut(f.Suggestion, "\n")
			fmt.Fprintf(&b, "      → %s\n", cut(first, 100))
		}
	}
	return b.String()
}
