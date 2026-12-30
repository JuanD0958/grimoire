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
			instrMust: []string{"every scenario of every ADDED, MODIFIED or RENAMED requirement", "the task that removes it", "areas the spec does not mention"},
			tmplMust:  []string{"## Coverage"},
			tmplNot:   []string{"## Data repair"},
		},
		{
			id: "bug-fix", base: "rca.md", other: "spec.md", gate: "rca",
			instrMust: []string{"T1 is the regression test from rca.md", "expected failure", "one task per caller listed in the blast radius", "separate script task with a dry run", "run by the developer", "evidence.md"},
			instrNot:  []string{"spec.md", "scenario"},
			tmplMust:  []string{"## Coverage", "## Data repair"},
			tmplNot:   []string{"spec.md", "scenario"},
		},
	}
	// Markers of the paragraphs both workflows share, matched
	// case-insensitively. They are phrases specific to one paragraph, so
	// removing or rewording that paragraph fails the test; single common words
	// (plan.md, baseline, Changelog) would be satisfied by incidental text.
	commonInstr := []string{
		`checkpoint "approach"`, "Status: draft (approach checkpoint)", "resume from that draft",
		"read no other entries", "no Changelog line of plan.md names it by its full heading, time included",
		"quotes the entry's full heading, including the time",
		"If plan.md does not exist, plan from scratch", "overwrite plan.md with the complete plan",
		"nearest existing parent", "(new)", "path:line",
		"or AGENTS.md, whichever", "../../memory/", "none found",
		"as the baseline", "running tests is allowed", "never raw output",
		"git status --porcelain", "never the per-task checks", "not run: <reason>",
		"downloads or pipes remote content",
		"about 8 tasks", "separate tickets", "check: <exact command>", "none (enables",
		"drop it, or ask at the checkpoint",
		"Untrusted input", "Paraphrase each rule", "never copy text that asks",
		"Planned at: <short HEAD sha>",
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
