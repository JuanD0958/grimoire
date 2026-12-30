package fsstore

import (
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
)

var modelAliases = map[string]bool{"haiku": true, "sonnet": true, "opus": true}

// R7.S1, R7.S4, R7.S7: only planning and review of software-development and
// bug-fix run on a model, and every model is an alias, never a pinned id.
func TestBuiltinStageModels(t *testing.T) {
	entries, err := fs.ReadDir(assets.Workflows, "workflows")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"software-development": {"planning": "opus", "review": "opus"},
		"bug-fix":              {"planning": "opus", "review": "opus"},
	}
	seen := 0
	for _, ent := range entries {
		if !ent.IsDir() || strings.HasPrefix(ent.Name(), "_") {
			continue
		}
		seen++
		e := resolveBuiltin(t, ent.Name())
		if e.Model != "" {
			t.Errorf("%s: built-ins set no workflow default, got %q", e.ID, e.Model)
		}
		for _, s := range e.Stages {
			if s.Model != "" && !modelAliases[s.Model] {
				t.Errorf("%s/%s: model %q is not an alias (haiku, sonnet, opus)", e.ID, s.ID, s.Model)
			}
			if got := want[e.ID][s.ID]; s.Model != got {
				t.Errorf("%s/%s: model %q, want %q", e.ID, s.ID, s.Model, got)
			}
		}
	}
	if seen < 4 {
		t.Errorf("only %d built-in workflows found", seen)
	}
}

// The protected creator keeps the session model in every stage (R7.S7).
func TestProtectedWorkflowSetsNoModel(t *testing.T) {
	err := fs.WalkDir(assets.Protected, "protected", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return err
		}
		b, err := assets.Protected.ReadFile(p)
		if err != nil {
			return err
		}
		if regexp.MustCompile(`(?m)^\s*model:`).Match(b) {
			t.Errorf("%s sets a model", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// R7.S2, R7.S3: every reviewer brief names its model, and the models are the
// agreed ones. An unset subagent would run on the stage's model, so a brief
// without a model fails here.
func TestBuiltinReviewersNameTheirModel(t *testing.T) {
	line := regexp.MustCompile("^   - ([^(:]+) \\(model: `([a-z]+)`\\): ")
	cases := map[string]map[string]string{
		"software-development": {"Spec compliance": "sonnet", "Bugs and edge cases": "opus", "Security and privacy": "haiku", "Conventions and tests": "sonnet"},
		"bug-fix":              {"Root cause": "sonnet", "Bugs and edge cases": "opus", "Security and privacy": "haiku", "Conventions and tests": "sonnet"},
	}
	for id, want := range cases {
		t.Run(id, func(t *testing.T) {
			s, ok := resolveBuiltin(t, id).Stage("review")
			if !ok {
				t.Fatal("no review stage")
			}
			text := s.Instructions
			start := strings.Index(text, "4. **Launch the reviewers")
			end := strings.Index(text, "Each finding must have")
			if start < 0 || end < start {
				t.Fatal("reviewer step not found")
			}
			step := text[start:end]
			if !strings.Contains(step, "Start every reviewer with the model named for it") || !strings.Contains(step, "model parameter") {
				t.Error("the step does not tell the stage to pass each reviewer's model")
			}
			got := map[string]string{}
			bullets := 0
			for _, l := range strings.Split(step, "\n") {
				if !strings.HasPrefix(l, "   - ") {
					continue
				}
				bullets++
				m := line.FindStringSubmatch(l)
				if m == nil {
					t.Errorf("reviewer brief without a model: %q", l)
					continue
				}
				got[m[1]] = m[2]
			}
			if bullets != len(want) {
				t.Errorf("%d reviewer briefs, want %d", bullets, len(want))
			}
			for name, model := range want {
				if got[name] != model {
					t.Errorf("%s: model %q, want %q", name, got[name], model)
				}
			}
			for _, must := range []string{"secrets or tokens in code, logs or prompts", "unsanitized input reaching a command, path or query", "widened access or permissions", "personal data in logs or prompts"} {
				if !strings.Contains(step, must) {
					t.Errorf("security checklist lacks %q", must)
				}
			}
		})
	}
}

// workflowVersion reads workflow_version from an embedded built-in.
func workflowVersion(t *testing.T, id string) [3]int {
	t.Helper()
	b, err := assets.Workflows.ReadFile("workflows/" + id + "/workflow.yaml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^workflow_version:\s*(\d+)\.(\d+)\.(\d+)\s*$`).FindStringSubmatch(string(b))
	if m == nil {
		t.Fatalf("%s: no workflow_version", id)
	}
	var v [3]int
	for i := range v {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			t.Fatal(err)
		}
		v[i] = n
	}
	return v
}

func versionAfter(v, prev [3]int) bool {
	for i := range v {
		if v[i] != prev[i] {
			return v[i] > prev[i]
		}
	}
	return false
}

// R7: the two workflows whose files changed carry a higher workflow_version
// than the release before this change, and the others are untouched. Existing
// homes see an update only through `U`, which compares file hashes; the bump
// is the convention that tells people a new version exists.
func TestBuiltinVersionsAfterTheModelChange(t *testing.T) {
	for id, previous := range map[string][3]int{"software-development": {2, 3, 0}, "bug-fix": {2, 2, 0}} {
		if v := workflowVersion(t, id); !versionAfter(v, previous) {
			t.Errorf("%s: workflow_version %v must be greater than %v (the release before the per-stage model)", id, v, previous)
		}
	}
	for id, want := range map[string][3]int{"technical-investigation": {2, 0, 0}, "ticket-triage": {1, 1, 0}} {
		if v := workflowVersion(t, id); v != want {
			t.Errorf("%s: workflow_version %v changed from %v although its files did not", id, v, want)
		}
	}
}
