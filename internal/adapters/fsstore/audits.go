package fsstore

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

var _ ports.AuditStore = (*Home)(nil)

// Schema names of the audit files.
const (
	SchemaAudit       = "audit"
	SchemaAuditRecord = "audit-record"
)

// AuditsDir is ~/.grimoire/audits: one record per audited workflow id.
func (h *Home) AuditsDir() string { return filepath.Join(h.Root, "audits") }

type auditLevelYAML struct {
	Dimension string `yaml:"dimension"`
	Level     int    `yaml:"level"`
	Band      string `yaml:"band,omitempty"`
	Reason    string `yaml:"reason"`
}

type auditFindingYAML struct {
	Rule       string `yaml:"rule"`
	Severity   string `yaml:"severity"`
	Stage      string `yaml:"stage,omitempty"`
	Message    string `yaml:"message"`
	Dimension  string `yaml:"dimension"`
	Suggestion string `yaml:"suggestion,omitempty"`
}

// auditYAML is both audit.yaml (without id, kind, date, hash, total, band
// and the level bands) and the stored record.
type auditYAML struct {
	ID            string             `yaml:"id,omitempty"`
	Kind          string             `yaml:"kind,omitempty"`
	RubricVersion int                `yaml:"rubric_version"`
	Model         string             `yaml:"model"`
	Date          string             `yaml:"date,omitempty"`
	Hash          string             `yaml:"hash,omitempty"`
	Total         *int               `yaml:"total,omitempty"`
	Band          string             `yaml:"band,omitempty"`
	Unreviewed    bool               `yaml:"unreviewed,omitempty"`
	Previous      *int               `yaml:"previous_total,omitempty"`
	Levels        []auditLevelYAML   `yaml:"levels"`
	Findings      []auditFindingYAML `yaml:"findings,omitempty"`
}

func (a auditYAML) report() workflow.AuditReport {
	r := workflow.AuditReport{RubricVersion: a.RubricVersion, Model: a.Model}
	for _, l := range a.Levels {
		r.Levels = append(r.Levels, workflow.AuditLevel{Dimension: l.Dimension, Level: l.Level, Reason: l.Reason})
	}
	for _, f := range a.Findings {
		r.Findings = append(r.Findings, workflow.AuditFinding{
			Rule: f.Rule, Severity: workflow.Severity(f.Severity), Stage: f.Stage, Message: f.Message,
			Dimension: f.Dimension, Suggestion: f.Suggestion,
		})
	}
	return r
}

// ParseAudit implements ports.AuditStore.
func (h *Home) ParseAudit(data []byte) (workflow.AuditReport, error) { return ParseAuditYAML(data) }

// ParseAuditYAML parses and schema-validates the bytes of an audit.yaml (the
// semantic checks are workflow.AuditReport.Validate). It needs no home.
func ParseAuditYAML(data []byte) (workflow.AuditReport, error) {
	if len(data) > workflow.MaxAuditFileBytes {
		return workflow.AuditReport{}, fmt.Errorf("audit.yaml is larger than %d KiB", workflow.MaxAuditFileBytes>>10)
	}
	if err := ValidateYAML(SchemaAudit, data); err != nil {
		return workflow.AuditReport{}, fmt.Errorf("audit.yaml: %w", err)
	}
	var a auditYAML
	if err := yaml.Unmarshal(data, &a); err != nil {
		return workflow.AuditReport{}, fmt.Errorf("audit.yaml: %w", err)
	}
	return a.report(), nil
}

// ReadAudit implements ports.AuditStore.
func (h *Home) ReadAudit(id string) (workflow.AuditRecord, bool, error) {
	none := workflow.AuditRecord{}
	if err := checkID(id); err != nil {
		return none, false, err
	}
	p, err := SafeJoin(h.AuditsDir(), id+".yaml")
	if err != nil {
		return none, false, err
	}
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > workflow.MaxAuditFileBytes {
		return none, false, nil
	}
	b, err := os.ReadFile(p)
	if err != nil || ValidateYAML(SchemaAuditRecord, b) != nil {
		return none, false, nil
	}
	var a auditYAML
	if yaml.Unmarshal(b, &a) != nil || a.ID != id || a.Total == nil {
		return none, false, nil
	}
	r := a.report()
	return workflow.AuditRecord{
		ID: a.ID, Kind: a.Kind, RubricVersion: a.RubricVersion, Model: a.Model, Date: a.Date, Hash: a.Hash,
		Total: *a.Total, Levels: r.Levels, Findings: r.Findings, Unreviewed: a.Unreviewed, Previous: a.Previous,
	}, true, nil
}

// WriteAudit implements ports.AuditStore.
func (h *Home) WriteAudit(rec workflow.AuditRecord) error {
	if err := checkID(rec.ID); err != nil {
		return err
	}
	p, err := SafeJoin(h.AuditsDir(), rec.ID+".yaml")
	if err != nil {
		return err
	}
	total := rec.Total
	a := auditYAML{
		ID: rec.ID, Kind: rec.Kind, RubricVersion: rec.RubricVersion, Model: rec.Model, Date: rec.Date, Hash: rec.Hash,
		Total: &total, Band: workflow.Band(total), Unreviewed: rec.Unreviewed, Previous: rec.Previous,
	}
	for _, l := range rec.Levels {
		a.Levels = append(a.Levels, auditLevelYAML{Dimension: l.Dimension, Level: l.Level, Band: workflow.Band(l.Level), Reason: l.Reason})
	}
	for _, f := range rec.Findings {
		a.Findings = append(a.Findings, auditFindingYAML{
			Rule: f.Rule, Severity: string(f.Severity), Stage: f.Stage, Message: f.Message, Dimension: f.Dimension, Suggestion: f.Suggestion,
		})
	}
	b, err := yaml.Marshal(a)
	if err != nil {
		return err
	}
	if err := ValidateYAML(SchemaAuditRecord, b); err != nil {
		return fmt.Errorf("audit record: %w", err)
	}
	if len(b) > workflow.MaxAuditFileBytes {
		return fmt.Errorf("audit record is larger than %d KiB", workflow.MaxAuditFileBytes>>10)
	}
	if err := os.MkdirAll(h.AuditsDir(), 0o755); err != nil {
		return err
	}
	return WriteFileAtomic(p, b, 0o644)
}
