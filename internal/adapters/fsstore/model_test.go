package fsstore

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/schemas"
)

// R1.S1, R1.S2, R6.S2: valid models in a stage and in workflow.yaml load and
// lint clean.
func TestModelLoadsAndLintsClean(t *testing.T) {
	dir := draft(t, map[string]string{
		"workflow.yaml":         "version: 1\nid: demo\nname: Demo\nmodel: sonnet\nstages: [one, two]\nprotocols: [checkpoints]\n",
		"stages/two/stage.yaml": stageYAML("two", "two", "model: opus\n"),
	})
	if got := lint(t, dir); len(got) != 0 {
		t.Fatalf("findings %+v", got)
	}
	l, err := loadWorkflowDir(dir, workflow.Local)
	if err != nil {
		t.Fatal(err)
	}
	if l.Def.Model != "sonnet" || l.Stages[0].Model != "" || l.Stages[1].Model != "opus" {
		t.Errorf("def %q stages %q %q", l.Def.Model, l.Stages[0].Model, l.Stages[1].Model)
	}
}

// R6.S1: a bad value is `invalid-model`, not a `schema` finding; a value of
// the wrong type is a schema problem.
func TestBadModelIsInvalidModelNotSchema(t *testing.T) {
	dir := draft(t, map[string]string{"stages/two/stage.yaml": stageYAML("two", "two", "model: \"Opus 5\"\n")})
	got := lint(t, dir)
	if find(got, "invalid-model", "two") == nil || find(got, "schema", "two") != nil || len(got) != 1 {
		t.Errorf("findings %+v", got)
	}
	dir = draft(t, map[string]string{"stages/two/stage.yaml": stageYAML("two", "two", "model: 5\n")})
	if got := lint(t, dir); find(got, "schema", "two") == nil {
		t.Errorf("a number is a schema problem: %+v", got)
	}
}

// R2.S6, R6.S3: models in overrides of a workflow that extends another.
func TestOverrideModelsInFiles(t *testing.T) {
	cases := map[string]struct {
		yaml  string
		stage string
	}{
		"overrides.model":  {"overrides:\n  model: Bad\n", ""},
		"stage override":   {"overrides:\n  stages:\n    rca:\n      model: Bad\n", "rca"},
		"top-level model":  {"model: opus\noverrides:\n  stages: {}\n", ""},
		"added stage":      {"overrides:\n  add_stages:\n    - {after: rca, dir: stages/extra}\n", "extra"},
		"all of them fine": {"overrides:\n  model: sonnet\n  stages:\n    rca:\n      model: opus\n", "-"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "bug-fix")
			files := map[string]string{
				"workflow.yaml":                "version: 1\nid: bug-fix\nextends: global:bug-fix\n" + c.yaml,
				"stages/extra/stage.yaml":      stageYAML("extra", "extra", "model: Bad\n"),
				"stages/extra/instructions.md": lintWords,
			}
			put(t, dir, files)
			got := lint(t, dir)
			if c.stage == "-" {
				if find(got, "invalid-model", "") != nil || find(got, "invalid-model", "rca") != nil || find(got, "schema", "") != nil {
					t.Errorf("findings %+v", got)
				}
				return
			}
			if find(got, "invalid-model", c.stage) == nil || find(got, "schema", c.stage) != nil {
				t.Errorf("findings %+v", got)
			}
		})
	}
}

// The scaffold written by `o` shows how to set a model and stays valid.
func TestScaffoldMentionsModel(t *testing.T) {
	root := filepath.Join(tempDir(t), ".grimoire")
	h, _ := NewHome(root, config.Defaults("rt", nil))
	_, _ = h.Init()
	p, err := h.ScaffoldOverride(tempDir(t), "software-development")
	if err != nil {
		t.Fatal(err)
	}
	b := mustRead(t, p)
	for _, want := range []string{"model: sonnet", "overrides:\n  stages: {}"} {
		if !strings.Contains(b, want) {
			t.Errorf("scaffold lacks %q:\n%s", want, b)
		}
	}
	if got := lint(t, filepath.Dir(p)); find(got, "schema", "") != nil {
		t.Errorf("scaffold is not valid: %+v", got)
	}
}

// An empty model in a plain field cannot be told from an absent key by the
// shape check, so the schema rejects it (minLength 1): both load and lint.
func TestEmptyModelIsRejectedBySchema(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		stage string
	}{
		"stage.yaml":    {map[string]string{"stages/two/stage.yaml": stageYAML("two", "two", "model: \"\"\n")}, "two"},
		"workflow.yaml": {map[string]string{"workflow.yaml": "version: 1\nid: demo\nname: Demo\nmodel: \"\"\nstages: [one, two]\nprotocols: [checkpoints]\n"}, ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := draft(t, c.files)
			if got := lint(t, dir); find(got, "schema", c.stage) == nil {
				t.Errorf("lint findings %+v", got)
			}
			if _, err := loadWorkflowDir(dir, workflow.Local); err == nil {
				t.Error("load accepted an empty model")
			}
		})
	}
	dir := filepath.Join(t.TempDir(), "bug-fix")
	put(t, dir, map[string]string{"workflow.yaml": "version: 1\nid: bug-fix\nextends: global:bug-fix\noverrides:\n  model: \"\"\n"})
	if got := lint(t, dir); find(got, "schema", "") == nil && find(got, "invalid-model", "") == nil {
		t.Errorf("an empty overrides.model passed lint: %+v", got)
	}
	if _, err := loadWorkflowDir(dir, workflow.Local); err == nil {
		t.Error("load accepted an empty overrides.model")
	}
}

// R8.S3: every `model` property in the schemas is a non-empty string. The
// name pattern is not in the schema on purpose: a bad non-empty value must be
// the lint rule `invalid-model`, not a generic `schema` finding (R6.S1).
func TestSchemasDeclareModelAsNonEmptyString(t *testing.T) {
	type prop struct {
		Type      string `json:"type"`
		MinLength int    `json:"minLength"`
		Pattern   string `json:"pattern"`
	}
	type node struct {
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties json.RawMessage            `json:"additionalProperties"`
	}
	load := func(raw json.RawMessage) node {
		var n node
		if err := json.Unmarshal(raw, &n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	root := func(file string) node {
		b, err := schemas.FS.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return load(b)
	}
	wf := root("workflow.schema.json")
	overrides := load(wf.Properties["overrides"])
	stageOverride := load(load(overrides.Properties["stages"]).AdditionalProperties)
	where := map[string]json.RawMessage{
		"stage.schema.json model":                       root("stage.schema.json").Properties["model"],
		"workflow.schema.json model":                    wf.Properties["model"],
		"workflow.schema.json overrides.model":          overrides.Properties["model"],
		"workflow.schema.json overrides.stages.*.model": stageOverride.Properties["model"],
	}
	for name, raw := range where {
		if raw == nil {
			t.Errorf("%s: missing", name)
			continue
		}
		var p prop
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		if p.Type != "string" || p.MinLength != 1 || p.Pattern != "" {
			t.Errorf("%s: %+v, want type string, minLength 1 and no pattern", name, p)
		}
	}
}
