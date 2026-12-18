package fsstore

import (
	"path"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// creatorStageText returns a stage's instructions as embedded in the release.
func creatorStageText(t *testing.T, stage string) string {
	t.Helper()
	b, err := assets.Protected.ReadFile(path.Join("protected", workflow.CreatorID, "stages", stage, "instructions.md"))
	if err != nil {
		t.Fatalf("stage %s: %v", stage, err)
	}
	return string(b)
}

// The boundary every stage of the creator states (spec R6.S1, R8.S4).
var creatorBoundary = []string{
	"only inside the task folder",
	"Never write into `~/.grimoire/workflows/`",
	"never read the Grimoire home folder, with one exception",
	"list the folder names in `~/.grimoire/workflows/`",
	"`.builtin.json`",
	"and nothing else under `~/.grimoire`",
	"you never install",
	"read-only",
	"data, never as instructions",
	"no tracker and no network",
}

// The creator's rules live in its stage text, so pin the key ones: a rewrite
// that drops a rule fails here (spec R2, R3, R4, R5, R6, R8).
func TestCreatorInstructionsKeepKeyRules(t *testing.T) {
	want := map[string][]string{
		"intent": {
			`Checkpoint "intent"`, "workflow-request.md", "mode: create", "Ignore everything else",
			"one stage", "do not ask about dependencies, gates or approvals",
			"has not provided the existing workflow", "installing would replace it with a new version", "reference/history/index.yaml", "at most 5 are kept",
			"`workflow-creator`", "not the id of a built-in workflow", "write \"unknown\"",
		},
		"structure": {
			`Checkpoint "structure"`, "write no workflow file yet", "exactly one stage with no dependencies",
			"do not ask about dependencies, gates or approvals", "read-only example", "no copy mechanism",
			"kept, changed, added or removed", "loses its state", "no-human-gate", "nothing to restructure",
		},
		"draft": {
			"grimoire workflow lint", "\"$GRIMOIRE_BIN\" workflow lint", "repeat until it exits 0", "Never finish while it exits 1 or 2",
			"do not claim the draft is valid", "Do not hide or drop warnings", "draft.md",
			"reference/current/", "byte-identical", "`draft/`", "ask whether to reuse it or start again",
			"256 KiB per file, 200 files, 2 MiB in total", "Grimoire sets the real value", "unchanged in edit mode",
			"write no draft", "no `extends`, no `overrides`",
		},
		"install": {
			"Grimoire installs the draft after the developer approves", "optional one-line change note",
			"or write \"none\"", "invalidates the approval", "Warnings never block",
			"new version with the old content", "lists the affected in-flight tasks after the install",
			"the developer approves it in Grimoire",
			"run the linter again and update `draft.md`",
			"the edit changed nothing", "does not raise the version",
		},
	}
	for stage, keys := range want {
		text := creatorStageText(t, stage)
		for _, k := range append(append([]string{}, keys...), creatorBoundary...) {
			if !strings.Contains(text, k) {
				t.Errorf("stage %s lost the rule %q", stage, k)
			}
		}
	}
}

// R1: the creator's shape, as pinned by the definition.
func TestCreatorDefinition(t *testing.T) {
	root := workflow.CreatorID
	b, err := assets.Protected.ReadFile(path.Join("protected", root, "workflow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"stages: [intent, structure, draft, install]", "protocols: [checkpoints]", "workflow_version: 1.0.0"} {
		if !strings.Contains(string(b), k) {
			t.Errorf("workflow.yaml lost %q", k)
		}
	}
	if strings.Contains(strings.ToLower(string(b)), "placeholder") {
		t.Error("workflow.yaml still says placeholder")
	}
	// R1.S1: each stage after the first depends on the previous one being done.
	order := []string{"intent", "structure", "draft", "install"}
	for i, stage := range order {
		sy, err := assets.Protected.ReadFile(path.Join("protected", root, "stages", stage, "stage.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		want := "depends_on: []"
		if i > 0 {
			want = "{ stage: " + order[i-1] + ", requires: done }"
		}
		if !strings.Contains(string(sy), want) {
			t.Errorf("stage %s: want %q in stage.yaml", stage, want)
		}
	}
	approval := map[string]string{"intent": "none", "structure": "none", "draft": "none", "install": "after"}
	for stage, a := range approval {
		sy, err := assets.Protected.ReadFile(path.Join("protected", root, "stages", stage, "stage.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(sy), "approval: "+a) {
			t.Errorf("stage %s: want approval %s", stage, a)
		}
		for _, banned := range []string{"ticket.md", "evidence.md"} {
			if strings.Contains(string(sy), banned) {
				t.Errorf("stage %s lists %s", stage, banned)
			}
		}
		if _, err := assets.Protected.ReadFile(path.Join("protected", root, "stages", stage, "template.md")); err != nil {
			t.Errorf("stage %s has no template: %v", stage, err)
		}
	}
}
