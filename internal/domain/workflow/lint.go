package workflow

import (
	"fmt"
	"slices"
)

// Severity is the tier of a lint finding.
type Severity string

// Severities. Errors mean the workflow cannot load or run; warnings mean it
// runs but looks suspicious.
const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// lintRules lists every rule id the linter can report, sorted. A test keeps
// it equal to the rule ids used in the lint code.
var lintRules = []string{
	"bad-approval", "base-skipped", "dependency-cycle", "duplicate-output",
	"duplicate-skill", "duplicate-stage", "file-too-large", "invalid-model",
	"invalid-name", "missing-stage", "no-human-gate", "no-stages", "path-escape", "schema",
	"secret-like", "short-instructions", "stage-id-mismatch", "undeclared-input",
	"unknown-dependency", "unknown-protocol", "unlisted-stage",
	"unproduced-input", "unused-approval",
}

// LintRuleIDs returns every rule id the linter can report, sorted, as a new
// slice. The workflow creator's instructions must name each one.
func LintRuleIDs() []string { return slices.Clone(lintRules) }

// Finding is one lint result. Stage is empty for workflow-level findings.
type Finding struct {
	Rule     string   `json:"rule"`
	Severity Severity `json:"severity"`
	Stage    string   `json:"stage"`
	Message  string   `json:"message"`
}

func errFinding(rule, stage, format string, a ...any) Finding {
	return Finding{Rule: rule, Severity: SeverityError, Stage: stage, Message: fmt.Sprintf(format, a...)}
}

func warnFinding(rule, stage, format string, a ...any) Finding {
	return Finding{Rule: rule, Severity: SeverityWarning, Stage: stage, Message: fmt.Sprintf(format, a...)}
}

// structuralFindings checks the merged workflow: ids and skills well-formed
// and unique, output artifacts unique and safe, dependencies existing, graph
// acyclic. Validate and the linter share it so they cannot drift. known lists
// extra stage ids that exist but could not be loaded: references to them are
// not reported as missing, and an all-failed workflow is not "without stages".
func structuralFindings(e Effective, known map[string]bool) []Finding {
	var out []Finding
	if !idPattern.MatchString(e.ID) {
		out = append(out, errFinding("invalid-name", "", "invalid workflow id %q", e.ID))
	}
	if len(e.Stages) == 0 && len(known) == 0 {
		out = append(out, errFinding("no-stages", "", "workflow has no stages"))
	}
	if e.Model != "" && !modelPattern.MatchString(e.Model) {
		out = append(out, errFinding("invalid-model", "", "invalid model %q for the workflow (want a lower-case name such as haiku, sonnet or opus)", e.Model))
	}
	ids, skills, outputs := map[string]bool{}, map[string]string{}, map[string]string{}
	for _, s := range e.Stages {
		if !idPattern.MatchString(s.ID) {
			out = append(out, errFinding("invalid-name", s.ID, "invalid stage id %q", s.ID))
		}
		if ids[s.ID] {
			out = append(out, errFinding("duplicate-stage", s.ID, "duplicate stage %q", s.ID))
		}
		ids[s.ID] = true
		if !skillPattern.MatchString(s.Skill) {
			out = append(out, errFinding("invalid-name", s.ID, "stage %s: invalid skill name %q", s.ID, s.Skill))
		}
		if prev, dup := skills[s.Skill]; dup {
			out = append(out, errFinding("duplicate-skill", s.ID, "duplicate skill %q (stages %s and %s)", s.Skill, prev, s.ID))
		} else {
			skills[s.Skill] = s.ID
		}
		if s.Model != "" && !modelPattern.MatchString(s.Model) {
			out = append(out, errFinding("invalid-model", s.ID, "stage %s: invalid model %q (want a lower-case name such as haiku, sonnet or opus)", s.ID, s.Model))
		}
		if s.Approval != ApprovalNone && s.Approval != ApprovalAfter {
			out = append(out, errFinding("bad-approval", s.ID, "stage %s: approval %q (want none|after)", s.ID, s.Approval))
		}
		if s.Approval == ApprovalAfter && len(s.Outputs) == 0 {
			out = append(out, errFinding("bad-approval", s.ID, "stage %s: approval after needs an output artifact", s.ID))
		}
		for _, o := range append(append([]string{}, s.Outputs...), s.Inputs...) {
			if !artifactPattern.MatchString(o) {
				out = append(out, errFinding("invalid-name", s.ID, "stage %s: invalid artifact name %q", s.ID, o))
			}
		}
		for _, o := range s.Outputs {
			if prev, dup := outputs[o]; dup {
				out = append(out, errFinding("duplicate-output", s.ID, "artifact %s is an output of both %s and %s", o, prev, s.ID))
			}
			outputs[o] = s.ID
		}
	}
	for _, s := range e.Stages {
		for _, d := range s.DependsOn {
			if !ids[d.Stage] && !known[d.Stage] {
				out = append(out, errFinding("unknown-dependency", s.ID, "stage %s depends on missing stage %q", s.ID, d.Stage))
			}
			switch d.Requires {
			case RequiresDone, RequiresApproved, RequiresPresent:
			default:
				out = append(out, errFinding("bad-approval", s.ID, "stage %s: requires %q (want done|approved|present)", s.ID, d.Requires))
			}
			if d.Requires == RequiresApproved {
				if dep, ok := e.Stage(d.Stage); ok && dep.Approval != ApprovalAfter {
					out = append(out, errFinding("bad-approval", s.ID, "stage %s requires %s approved, but %s has no approval", s.ID, d.Stage, d.Stage))
				}
			}
		}
	}
	if cyc := cycle(e); cyc != "" {
		out = append(out, errFinding("dependency-cycle", "", "dependency cycle: %s", cyc))
	}
	return out
}
