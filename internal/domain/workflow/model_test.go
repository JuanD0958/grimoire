package workflow

import (
	"strings"
	"testing"
)

func strp(s string) *string { return &s }

func stageModel(t *testing.T, e Effective, id string) string {
	t.Helper()
	s, ok := e.Stage(id)
	if !ok {
		t.Fatalf("no stage %s", id)
	}
	return s.Model
}

// R1.S3: a workflow without any model hashes exactly as it did before the
// field existed. The literal was computed on the code before this change.
func TestNoModelKeepsTheHash(t *testing.T) {
	const before = "sha256:48b5d10dbef2580bb53e1b55cbbb7eb1da22114aa84e812fdd24e1e14dfa8578"
	e, err := Resolve(base(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if e.Hash != before {
		t.Errorf("hash changed for a workflow without models: %s", e.Hash)
	}
	for _, s := range e.Stages {
		if s.Model != "" {
			t.Errorf("stage %s has model %q", s.ID, s.Model)
		}
	}
}

// R1.S1, R1.S2: stage model, workflow default, and which wins.
func TestResolveModels(t *testing.T) {
	b := base()
	b.Stages[1].Model = "opus" // planning
	e, err := Resolve(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := stageModel(t, e, "planning"); got != "opus" {
		t.Errorf("planning = %q", got)
	}
	if got := stageModel(t, e, "review"); got != "" {
		t.Errorf("review = %q, want none", got)
	}

	b = base()
	b.Def.Model = "sonnet"
	b.Stages[3].Model = "opus" // review
	e, err = Resolve(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := stageModel(t, e, "review"); got != "opus" {
		t.Errorf("review = %q, want its own model", got)
	}
	for _, id := range []string{"research", "planning", "implementation", "feedback"} {
		if got := stageModel(t, e, id); got != "sonnet" {
			t.Errorf("%s = %q, want the default", id, got)
		}
	}
	if e.Provenance["planning.model"] != Global || e.Provenance["review.model"] != Global {
		t.Errorf("provenance %v", e.Provenance)
	}
	if e.Hash == "" || strings.Contains(e.Hash, "48b5d10d") {
		t.Errorf("hash should change when models are set: %s", e.Hash)
	}
}

func extending(o *Overrides) *Loaded {
	return &Loaded{Source: Local, Def: Def{ID: "software-development", Extends: "global:software-development", Overrides: o}}
}

// R2.S1: a stage override beats the stage's own model, with local provenance.
func TestOverrideStageModel(t *testing.T) {
	b := base()
	b.Stages[3].Model = "opus"
	e, err := Resolve(b, extending(&Overrides{Stages: map[string]StageOverride{"review": {Model: strp("sonnet")}}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := stageModel(t, e, "review"); got != "sonnet" {
		t.Errorf("review = %q", got)
	}
	if e.Provenance["review.model"] != Local {
		t.Errorf("provenance %v", e.Provenance)
	}
}

// R2.S2: overrides.model replaces the default for stages without their own
// model; a stage that has one keeps it.
func TestOverrideDefaultModel(t *testing.T) {
	b := base()
	b.Def.Model = "sonnet"
	b.Stages[3].Model = "opus"
	e, err := Resolve(b, extending(&Overrides{Model: strp("haiku")}))
	if err != nil {
		t.Fatal(err)
	}
	if got := stageModel(t, e, "research"); got != "haiku" {
		t.Errorf("research = %q", got)
	}
	if got := stageModel(t, e, "review"); got != "opus" {
		t.Errorf("review = %q, want its own", got)
	}
	if e.Model != "haiku" || e.Provenance["research.model"] != Local || e.Provenance["review.model"] != Global {
		t.Errorf("default %q provenance %v", e.Model, e.Provenance)
	}
}

// R2.S3: an added stage carries its own model with local provenance.
func TestAddedStageModel(t *testing.T) {
	e, err := Resolve(base(), extending(&Overrides{AddStages: []AddStage{{After: "review", Stage: Stage{
		ID: "security-review", Name: "Security", Skill: "security-review", Model: "haiku",
		DependsOn: []Dependency{{Stage: "review"}}, Outputs: []string{"security.md"},
	}}}}))
	if err != nil {
		t.Fatal(err)
	}
	if got := stageModel(t, e, "security-review"); got != "haiku" || e.Provenance["security-review.model"] != Local {
		t.Errorf("model %q provenance %v", got, e.Provenance)
	}
}

// R2.S4: a top-level model next to extends would be ignored, so it is an error.
func TestTopLevelModelWithExtendsIsRejected(t *testing.T) {
	l := extending(nil)
	l.Def.Model = "opus"
	_, err := Resolve(base(), l)
	if err == nil || !strings.Contains(err.Error(), "overrides.model") {
		t.Errorf("err = %v", err)
	}
}

// R2.S5: an override for a stage that does not exist is the usual error.
func TestOverrideModelUnknownStage(t *testing.T) {
	_, err := Resolve(base(), extending(&Overrides{Stages: map[string]StageOverride{"nope": {Model: strp("opus")}}}))
	if err == nil || !strings.Contains(err.Error(), `unknown stage "nope"`) {
		t.Errorf("err = %v", err)
	}
}

// An empty override value is refused, so it cannot silently clear a model or
// be silently refilled from the default; the linter rejects the same values.
func TestEmptyOverrideModelIsRejected(t *testing.T) {
	empty := ""
	cases := map[string]*Overrides{
		"overrides.model": {Model: &empty},
		"stage override":  {Stages: map[string]StageOverride{"review": {Model: &empty}}},
	}
	for name, o := range cases {
		t.Run(name, func(t *testing.T) {
			b := base()
			b.Def.Model = "sonnet"
			b.Stages[3].Model = "haiku"
			if _, err := Resolve(b, extending(o)); err == nil || !strings.Contains(err.Error(), "must not be empty") {
				t.Errorf("Resolve err = %v", err)
			}
			if got := Lint(LintInput{Loaded: *extending(o)}); !hasRule(got, "invalid-model") {
				t.Errorf("lint findings %+v", got)
			}
		})
	}
}
