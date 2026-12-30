package workflow

import (
	"slices"
	"strings"
	"testing"
)

var modelCases = []struct {
	value string
	ok    bool
}{
	{"haiku", true},
	{"sonnet", true},
	{"opus", true},
	{"opus-5-5", true},
	{"opus[1m]", true},
	{"a", true},
	{strings.Repeat("a", 64), true},
	{strings.Repeat("a", 65), false},
	{"Opus", false},
	{"opus 5", false},
	{"opus:5", false},
	{`opus"`, false},
	{"opus\nmodel: x", false},
	{"-opus", false},
	{"opus\u200b", false},
}

func hasRule(fs []Finding, rule string) bool {
	return slices.Contains(rules(fs), rule)
}

// R1.S4, R1.S5, R6.S4: the same values are accepted or rejected by
// load-time validation and by the linter, for a stage and for the default.
func TestModelShapeAgreesInValidateAndLint(t *testing.T) {
	for _, c := range modelCases {
		t.Run(c.value, func(t *testing.T) {
			// stage model
			l := base()
			l.Stages[1].Model = c.value
			_, verr := Resolve(l, nil)
			lf := Lint(LintInput{Loaded: *l, Protocols: map[string]bool{}})
			if (verr == nil) != c.ok || hasRule(lf, "invalid-model") == c.ok {
				t.Errorf("stage: ok=%v validate err=%v lint=%v", c.ok, verr, lf)
			}
			// workflow default
			l = base()
			l.Def.Model = c.value
			_, verr = Resolve(l, nil)
			lf = Lint(LintInput{Loaded: *l, Protocols: map[string]bool{}})
			if (verr == nil) != c.ok || hasRule(lf, "invalid-model") == c.ok {
				t.Errorf("default: ok=%v validate err=%v lint=%v", c.ok, verr, lf)
			}
		})
	}
}

// R6.S1: the finding names the stage and the value; R6.S6: it names no runtime.
func TestInvalidModelFinding(t *testing.T) {
	in := cleanInput()
	stageOf(&in, "two").Model = "Opus 5"
	got := Lint(in)
	if len(got) != 1 {
		t.Fatalf("findings %+v", got)
	}
	f := got[0]
	if f.Rule != "invalid-model" || f.Severity != SeverityError || f.Stage != "two" || !strings.Contains(f.Message, "Opus 5") {
		t.Errorf("%+v", f)
	}
	// R6.S6: the message is plain text; the architecture tests keep every
	// runtime name out of this package, so none can appear here.
	if strings.ContainsAny(f.Message, "\n\r") {
		t.Errorf("message is not one line: %q", f.Message)
	}
}

// R1.S4: control characters in a value never reach a message raw.
func TestInvalidModelMessageIsPrintable(t *testing.T) {
	in := cleanInput()
	stageOf(&in, "one").Model = "x\x1b[31m\ny"
	for _, f := range Lint(in) {
		if strings.ContainsAny(f.Message, "\x1b\n") {
			t.Errorf("raw control character in %q", f.Message)
		}
	}
	l := base()
	l.Stages[0].Model = "x\x1b[31m\ny"
	_, err := Resolve(l, nil)
	if err == nil || strings.ContainsAny(err.Error(), "\x1b") {
		t.Errorf("validate error %q", err)
	}
}

// R6.S2: valid models, on a stage and as the default, are clean.
func TestValidModelsLintClean(t *testing.T) {
	in := cleanInput()
	in.Loaded.Def.Model = "sonnet"
	stageOf(&in, "two").Model = "opus"
	if got := Lint(in); len(got) != 0 {
		t.Errorf("findings %+v", got)
	}
}

// R6.S3, R2.S6: overrides are checked, a top-level model next to extends is an
// error, and other stages are still linted.
func TestLintOverrideModels(t *testing.T) {
	bad := "Bad Model"
	ok := "sonnet"
	secret := "key = AKIA" + strings.Repeat("A", 16)
	cases := []struct {
		name  string
		def   Def
		stage string
	}{
		{"overrides.model", Def{Overrides: &Overrides{Model: &bad}}, ""},
		{"stage override", Def{Overrides: &Overrides{Stages: map[string]StageOverride{"review": {Model: &bad}}}}, "review"},
		{"added stage", Def{Overrides: &Overrides{AddStages: []AddStage{{After: "review", Stage: Stage{ID: "sec", Model: "Bad Model"}}}}}, "sec"},
		{"top-level model", Def{Model: "opus"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.def.ID, c.def.Extends = "bug-fix", "global:bug-fix"
			if c.def.Overrides == nil {
				c.def.Overrides = &Overrides{}
			}
			if c.def.Overrides.Stages == nil {
				c.def.Overrides.Stages = map[string]StageOverride{}
			}
			c.def.Overrides.Stages["context"] = StageOverride{Instructions: &InstructionsOverride{Mode: "append", File: "x.md", Text: secret}}
			got := Lint(LintInput{Loaded: Loaded{Def: c.def}})
			var found *Finding
			for i := range got {
				if got[i].Rule == "invalid-model" {
					found = &got[i]
				}
			}
			if found == nil || found.Severity != SeverityError || found.Stage != c.stage {
				t.Errorf("findings %+v", got)
			}
			if !hasRule(got, "secret-like") {
				t.Errorf("the other rules did not run: %+v", got)
			}
		})
	}
	// A valid override is clean (apart from the usual base-skipped note).
	got := Lint(LintInput{Loaded: Loaded{Def: Def{ID: "bug-fix", Extends: "global:bug-fix", Overrides: &Overrides{
		Model: &ok, Stages: map[string]StageOverride{"review": {Model: &ok}},
	}}}})
	if r := rules(got); !slices.Equal(r, []string{"base-skipped"}) {
		t.Errorf("rules %v", r)
	}
}

// R4.S3: a well-formed id that does not exist loads; only the runtime knows.
func TestWellFormedUnknownModelLoads(t *testing.T) {
	l := base()
	l.Def.Model = "opus-9-9"
	if _, err := Resolve(l, nil); err != nil {
		t.Errorf("err %v", err)
	}
}
