package workflows

import (
	"fmt"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// AuditStatus is the latest audit of a workflow as the Workflows tab shows it.
// All text comes from a record Grimoire wrote after escaping it.
type AuditStatus struct {
	Kind          string
	Total         int
	Band          string
	Date          string // RFC 3339, UTC
	RubricVersion int
	Model         string                  // as reported by the audit session
	Dimensions    []AuditDimensionReview  // worst first
	Findings      []workflow.AuditFinding // most important first
	// Due says a re-audit is due; Why is the reason, in a plain sentence.
	Due bool
	Why string
	// Unreviewed says a re-score stored by Grimoire without a review; Previous
	// is the score this record replaced, nil when there was none.
	Unreviewed bool
	Previous   *int
	// ModelNote is information only: the audit's model differs from the one
	// new sessions are configured with. Empty when it doesn't or is unknown.
	ModelNote string
}

// auditStatus reads the record of a global workflow row. It never fails: a
// missing or unreadable record is "never audited".
func (s *Service) auditStatus(sum Summary) *AuditStatus {
	if s.audits == nil || s.installer == nil {
		return nil
	}
	if ok, _ := sum.Auditable(); !ok {
		return nil
	}
	rec, ok, err := s.audits.ReadAudit(sum.ID)
	if err != nil || !ok {
		return nil
	}
	inst, err := s.installer.Installed(sum.ID)
	if err != nil || !inst.Exists {
		return nil
	}
	st := &AuditStatus{
		Kind: rec.Kind, Total: rec.Total, Band: workflow.Band(rec.Total), Date: rec.Date,
		RubricVersion: rec.RubricVersion, Model: rec.Model, Unreviewed: rec.Unreviewed, Previous: rec.Previous,
	}
	st.Due, st.Why = workflow.AuditDue(rec, workflow.ContentHash(inst.Snapshot))
	rep := rec.Report()
	for _, d := range rep.DimensionRows() {
		st.Dimensions = append(st.Dimensions, AuditDimensionReview{ID: d.ID, Name: d.Name, Weight: d.Weight, Level: d.Level, Band: d.Band, Reason: d.Reason})
	}
	st.Findings = rep.RankedFindings()
	if s.model != "" && rec.Model != "" && rec.Model != "unknown" && rec.Model != s.model {
		st.ModelNote = fmt.Sprintf("audited with %s; new sessions are configured with %s", rec.Model, s.model)
	}
	return st
}
