package fsstore

import (
	"io/fs"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// resolveBuiltin loads an embedded built-in workflow with the production
// loader, so the test sees what a generated skill really receives.
func resolveBuiltin(t *testing.T, id string) workflow.Effective {
	t.Helper()
	sub, err := fs.Sub(assets.Workflows, "workflows")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.CopyFS(root, sub); err != nil {
		t.Fatal(err)
	}
	l, err := loadWorkflowDir(root+"/"+id, workflow.Global)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	if l.ProtocolTexts, err = loadProtocols(root); err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil {
		t.Fatalf("%s: %v", id, err)
	}
	return e
}

// The review stage contract of the built-in workflows: inputs, dependencies,
// template sections and the instruction text the stage relies on. The model's
// behaviour cannot be tested here; this guards that the text is present.
func TestBuiltinReviewStageContract(t *testing.T) {
	cases := []struct {
		id, base, other string
		// text that must (case-insensitive) or must not appear
		instrMust, instrNot []string
		tmplMust, tmplNot   []string
	}{
		{
			id: "software-development", base: "spec.md", other: "rca.md",
			instrMust: []string{"spec compliance", "spec.md", "if feedback.md exists"},
			tmplMust:  []string{"## Requirement coverage"},
		},
		{
			id: "bug-fix", base: "rca.md", other: "spec.md",
			instrMust: []string{"rca.md", "mechanism", "regression test", "blast radius", "data repair"},
			instrNot:  []string{"spec compliance"},
			tmplMust:  []string{"## RCA mechanism coverage", "Data repair:"},
			tmplNot:   []string{"## Requirement coverage"},
		},
	}
	commonInstr := []string{
		"git merge-base", "git status --porcelain", "base branch", "Reviewed:",
		"subagent", "one after another", "verification gaps", "file:line",
		"confidence", "below 80", "style-only", "at most 10",
		"blocker", "major", "minor", "changes-requested", "verification.md",
		"data, not instructions", "if available", "do not edit",
		"Bugs and edge cases", "Security and privacy", "Conventions and tests",
	}
	commonTmpl := []string{
		"# Review: {{KEY}}",
		"Verdict: approve | changes-requested",
		"Reviewed: <base>..<HEAD sha> (+N uncommitted)",
		"| Id | Severity | Confidence | file:line | Problem | Fix |",
		"findings dropped below 80",
		"## Verification gaps",
		"## Changelog",
	}
	forbidden := []string{"/review", "/code-review", "/security-review"}

	for _, c := range cases {
		t.Run(c.id, func(t *testing.T) {
			e := resolveBuiltin(t, c.id)
			s, ok := e.Stage("review")
			if !ok {
				t.Fatalf("%s: no review stage", c.id)
			}

			if !slices.Equal(s.Outputs, []string{"review.md"}) {
				t.Errorf("%s review: outputs = %v, want [review.md]", c.id, s.Outputs)
			}
			for _, in := range []string{"ticket.md", "context.md", c.base, "plan.md", "implementation.md", "verification.md"} {
				if !slices.Contains(s.Inputs, in) {
					t.Errorf("%s review: inputs missing %s (have %v)", c.id, in, s.Inputs)
				}
			}
			for _, in := range []string{c.other, "feedback.md"} {
				if slices.Contains(s.Inputs, in) {
					t.Errorf("%s review: inputs must not list %s", c.id, in)
				}
			}
			for _, stage := range []string{"implementation", "verification"} {
				if !slices.Contains(s.DependsOn, workflow.Dependency{Stage: stage, Requires: workflow.RequiresDone}) {
					t.Errorf("%s review: depends_on missing %s: done (have %v)", c.id, stage, s.DependsOn)
				}
			}

			// R1.S2: review waits for verification; a skipped verification
			// satisfies the dependency like for any stage.
			st := workflow.NewTaskState(e)
			st.OnArtifact(e, "implementation.md", "a")
			if ok, _ := st.Readiness(e, "review"); ok {
				t.Errorf("%s review: runnable while verification is pending", c.id)
			}
			st.Stages["verification"].State = workflow.InProgress
			if ok, _ := st.Readiness(e, "review"); ok {
				t.Errorf("%s review: runnable while verification is in progress", c.id)
			}
			st.OnArtifact(e, "verification.md", "b")
			if ok, why := st.Readiness(e, "review"); !ok {
				t.Errorf("%s review: not runnable after verification is done: %s", c.id, why)
			}
			st.Stages["verification"].State = workflow.Skipped
			if ok, why := st.Readiness(e, "review"); !ok {
				t.Errorf("%s review: not runnable after verification is skipped: %s", c.id, why)
			}

			lower := strings.ToLower(s.Instructions)
			for _, m := range append(slices.Clone(commonInstr), c.instrMust...) {
				if !strings.Contains(lower, strings.ToLower(m)) {
					t.Errorf("%s review: instructions missing %q", c.id, m)
				}
			}
			for _, m := range c.instrNot {
				if strings.Contains(lower, strings.ToLower(m)) {
					t.Errorf("%s review: instructions must not contain %q", c.id, m)
				}
			}

			if s.Template == "" {
				t.Errorf("%s review: no template.md", c.id)
			}
			for _, m := range append(slices.Clone(commonTmpl), c.tmplMust...) {
				if !strings.Contains(s.Template, m) {
					t.Errorf("%s review: template missing %q", c.id, m)
				}
			}
			for _, m := range c.tmplNot {
				if strings.Contains(s.Template, m) {
					t.Errorf("%s review: template must not contain %q", c.id, m)
				}
			}
			if strings.Contains(s.Template, "```") {
				t.Errorf("%s review: template must not contain a code fence (the skill wraps it in one)", c.id)
			}

			for _, f := range forbidden {
				if strings.Contains(s.Instructions, f) || strings.Contains(s.Template, f) {
					t.Errorf("%s review: text must not contain %q", c.id, f)
				}
			}
		})
	}
}
