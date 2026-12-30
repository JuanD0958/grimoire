package fsstore

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// The planning stage contract of the built-in workflows: inputs, gate,
// template sections and the instruction text the stage relies on. The model's
// behaviour cannot be tested here; this guards that the text is present. The
// shared paragraphs are asserted with one marker list so the two workflows
// cannot drift apart.
func TestBuiltinPlanningStageContract(t *testing.T) {
	cases := []struct {
		id, base, other, gate string
		instrMust, instrNot   []string
		tmplMust, tmplNot     []string
	}{
		{
			id: "software-development", base: "spec.md", other: "rca.md", gate: "spec",
			instrMust: []string{"spec.md", "coverage", "REMOVED", "areas the spec does not mention"},
			tmplMust:  []string{"## Coverage"},
			tmplNot:   []string{"## Data repair"},
		},
		{
			id: "bug-fix", base: "rca.md", other: "spec.md", gate: "rca",
			instrMust: []string{"rca.md", "evidence.md", "regression test", "blast radius", "data repair", "dry run", "expected failure"},
			instrNot:  []string{"spec.md", "scenario"},
			tmplMust:  []string{"## Coverage", "## Data repair"},
			tmplNot:   []string{"spec.md", "scenario"},
		},
	}
	// Markers of the paragraphs both workflows share, matched case-insensitively.
	commonInstr := []string{
		`checkpoint "approach"`, "draft", "check:", "(new)", "nearest existing parent",
		"baseline", "not run:", "git status --porcelain", "path:line",
		"or AGENTS.md, whichever", "memory", "none found", "about 8",
		"none (enables", "paraphrase", "untrusted", "Planned at", "does not exist",
		"plan.md", "Changelog",
	}
	commonTmpl := []string{
		"# Plan: {{KEY}}",
		"Planned at:",
		"## Approach",
		"## Rules that apply",
		"## Commands",
		"## Tasks",
		"- [ ] T1",
		"## Tests and verification",
		"## Risks and rollback",
		"## Out of scope",
		"## Needs the developer",
		"## Decisions (from checkpoints)",
		"## Changelog",
	}

	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			e := resolveBuiltin(t, c.id)
			s, ok := e.Stage("planning")
			if !ok {
				t.Fatalf("%s: no planning stage", c.id)
			}

			t.Run("inputs", func(t *testing.T) {
				if !slices.Equal(s.Outputs, []string{"plan.md"}) {
					t.Errorf("%s planning: outputs = %v, want [plan.md]", c.id, s.Outputs)
				}
				if s.Approval != workflow.ApprovalAfter {
					t.Errorf("%s planning: approval = %v, want after", c.id, s.Approval)
				}
				if !slices.Contains(s.DependsOn, workflow.Dependency{Stage: c.gate, Requires: workflow.RequiresApproved}) {
					t.Errorf("%s planning: depends_on missing %s: approved (have %v)", c.id, c.gate, s.DependsOn)
				}
				for _, in := range []string{"ticket.md", "context.md", c.base, "plan.md", "evidence.md"} {
					if !slices.Contains(s.Inputs, in) {
						t.Errorf("%s planning: inputs missing %s (have %v)", c.id, in, s.Inputs)
					}
				}
				// feedback.md is shared with the feedback stage: named in the
				// text only, never declared.
				for _, in := range []string{c.other, "feedback.md"} {
					if slices.Contains(s.Inputs, in) {
						t.Errorf("%s planning: inputs must not list %s", c.id, in)
					}
				}
			})

			t.Run("template", func(t *testing.T) {
				if s.Template == "" {
					t.Fatalf("%s planning: no template.md", c.id)
				}
				for _, m := range append(slices.Clone(commonTmpl), c.tmplMust...) {
					if !strings.Contains(s.Template, m) {
						t.Errorf("%s planning: template missing %q", c.id, m)
					}
				}
				lower := strings.ToLower(s.Template)
				for _, m := range c.tmplNot {
					if strings.Contains(lower, strings.ToLower(m)) {
						t.Errorf("%s planning: template must not contain %q", c.id, m)
					}
				}
				if strings.Contains(s.Template, "```") {
					t.Errorf("%s planning: template must not contain a code fence (the skill wraps it in one)", c.id)
				}
			})

			t.Run("instructions", func(t *testing.T) {
				lower := strings.ToLower(s.Instructions)
				// Reject writes "## <stage name> feedback (<date and time>)":
				// the stage must read exactly its own entries.
				heading := s.Name + " feedback ("
				for _, m := range append(append(slices.Clone(commonInstr), heading), c.instrMust...) {
					if !strings.Contains(lower, strings.ToLower(m)) {
						t.Errorf("%s planning: instructions missing %q", c.id, m)
					}
				}
				for _, m := range c.instrNot {
					if strings.Contains(lower, strings.ToLower(m)) {
						t.Errorf("%s planning: instructions must not contain %q", c.id, m)
					}
				}
			})

			// The draft saved at the "approach" stop already moves the stage to
			// awaiting approval; the final write must make an approved draft
			// stale so implementation waits for a new approval.
			t.Run("draft and approval state", func(t *testing.T) {
				st := workflow.NewTaskState(e)
				st.OnArtifact(e, "plan.md", "draft")
				if got := st.State("planning").State; got != workflow.AwaitingApproval {
					t.Fatalf("%s planning: after a draft write state = %s, want awaiting-approval", c.id, got)
				}
				if err := st.Approve(e, "planning", "dev", time.Now(), "draft"); err != nil {
					t.Fatal(err)
				}
				if ok, why := st.Readiness(e, "implementation"); !ok {
					t.Fatalf("%s planning: implementation not runnable after approval: %s", c.id, why)
				}
				st.OnArtifact(e, "plan.md", "final")
				if !st.State("planning").Stale {
					t.Errorf("%s planning: final write after approving the draft must mark the stage stale", c.id)
				}
				if ok, _ := st.Readiness(e, "implementation"); ok {
					t.Errorf("%s planning: implementation runnable while the plan is stale", c.id)
				}
			})
		})
	}
}
