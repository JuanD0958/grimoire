package workflow

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const longText = "Read the inputs carefully, do the work for this stage, write the output file, and stop at a checkpoint so that the developer can confirm the result before the next stage starts running."

// cleanInput is a small workflow that lints without findings.
func cleanInput() LintInput {
	return LintInput{
		Loaded: Loaded{Def: Def{Version: 1, ID: "demo", Stages: []string{"one", "two", "three"}, Protocols: []string{"checkpoints"}},
			Stages: []Stage{
				{ID: "one", Name: "One", Skill: "one", Inputs: []string{"ticket.md"}, Outputs: []string{"one.md"}, Approval: ApprovalAfter, Instructions: longText},
				{ID: "two", Name: "Two", Skill: "two", DependsOn: []Dependency{{Stage: "one", Requires: RequiresApproved}}, Inputs: []string{"ticket.md", "one.md"}, Outputs: []string{"two.md"}, Instructions: longText},
				{ID: "three", Name: "Three", Skill: "three", DependsOn: []Dependency{{Stage: "two"}}, Inputs: []string{"two.md"}, Outputs: []string{"three.md"}, Instructions: longText},
			}},
		Protocols: map[string]bool{"checkpoints": true},
	}
}

func stageOf(in *LintInput, id string) *Stage {
	for i := range in.Loaded.Stages {
		if in.Loaded.Stages[i].ID == id {
			return &in.Loaded.Stages[i]
		}
	}
	panic("no stage " + id)
}

func rules(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	return out
}

func TestLintClean(t *testing.T) {
	if got := Lint(cleanInput()); len(got) != 0 {
		t.Fatalf("clean workflow has findings: %+v", got)
	}
}

// Each case must produce its rule (failing) and the clean input must not
// (passing, covered by TestLintClean).
func TestLintRules(t *testing.T) {
	cases := []struct {
		rule     string
		severity Severity
		stage    string
		mutate   func(in *LintInput)
		contains string
	}{
		{"unknown-dependency", SeverityError, "two", func(in *LintInput) { stageOf(in, "two").DependsOn[0].Stage = "sepc" }, "sepc"},
		{"dependency-cycle", SeverityError, "", func(in *LintInput) {
			stageOf(in, "one").DependsOn = []Dependency{{Stage: "three"}}
		}, "one → three → two → one"},
		{"duplicate-skill", SeverityError, "three", func(in *LintInput) { stageOf(in, "three").Skill = "one" }, "stages one and three"},
		{"duplicate-output", SeverityError, "three", func(in *LintInput) { stageOf(in, "three").Outputs = []string{"one.md"} }, "one and three"},
		{"duplicate-stage", SeverityError, "two", func(in *LintInput) { in.Loaded.Def.Stages = append(in.Loaded.Def.Stages, "two") }, "more than once"},
		{"invalid-name", SeverityError, "one", func(in *LintInput) { stageOf(in, "one").Skill = "Bad Skill!" }, "invalid skill"},
		{"no-stages", SeverityError, "", func(in *LintInput) { in.Loaded.Stages = nil; in.Loaded.Def.Stages = nil }, "no stages"},
		{"bad-approval", SeverityError, "two", func(in *LintInput) { stageOf(in, "one").Approval = ApprovalNone }, "no approval"},
		{"unknown-protocol", SeverityError, "", func(in *LintInput) { in.Loaded.Def.Protocols = []string{"checkpoints", "evidnce"} }, "evidnce"},
		{"unproduced-input", SeverityWarning, "two", func(in *LintInput) { stageOf(in, "two").Inputs = []string{"design.md"} }, "design.md"},
		{"unproduced-input", SeverityWarning, "one", func(in *LintInput) { stageOf(in, "one").Inputs = []string{"three.md"} }, "stage three"},
		{"unused-approval", SeverityWarning, "one", func(in *LintInput) {
			stageOf(in, "two").DependsOn = []Dependency{{Stage: "one", Requires: RequiresDone}}
		}, "blocks nothing"},
		{"short-instructions", SeverityWarning, "two", func(in *LintInput) {
			stageOf(in, "two").Instructions = "Do the thing in twelve words or fewer, please, and then stop."
		}, "word(s)"},
		{"short-instructions", SeverityWarning, "two", func(in *LintInput) { stageOf(in, "two").Instructions = " \n" }, "empty"},
		{"undeclared-input", SeverityWarning, "three", func(in *LintInput) { stageOf(in, "three").Instructions = longText + " Read one.md first." }, "one.md"},
		{"no-human-gate", SeverityWarning, "", func(in *LintInput) {
			stageOf(in, "one").Approval = ApprovalNone
			stageOf(in, "two").DependsOn = []Dependency{{Stage: "one"}}
			for i := range in.Loaded.Stages {
				in.Loaded.Stages[i].Instructions = strings.ReplaceAll(longText, "checkpoint", "pause")
			}
		}, "never asked"},
		{"secret-like", SeverityWarning, "two", func(in *LintInput) {
			stageOf(in, "two").Instructions = longText + "\nUse ghp_" + strings.Repeat("a1", 20) + " to log in.\n"
		}, "line 2"},
		{"secret-like", SeverityWarning, "two", func(in *LintInput) {
			stageOf(in, "two").Instructions = longText + "\npassword: hunter2hunter2\n"
		}, "assigned secret value"},
		{"base-skipped", SeverityWarning, "", func(in *LintInput) {
			in.Loaded.Def.Extends = "global:bug-fix"
			in.Loaded.Stages = nil
		}, "global:bug-fix"},
	}
	covered := map[string]bool{}
	for i, c := range cases {
		t.Run(fmt.Sprintf("%s/%d", c.rule, i), func(t *testing.T) {
			in := cleanInput()
			c.mutate(&in)
			var hit *Finding
			got := Lint(in)
			for j := range got {
				if got[j].Rule == c.rule && got[j].Stage == c.stage {
					hit = &got[j]
				}
			}
			if hit == nil {
				t.Fatalf("no %s finding for stage %q in %+v", c.rule, c.stage, got)
			}
			if hit.Severity != c.severity || !strings.Contains(hit.Message, c.contains) {
				t.Errorf("finding %+v: want severity %s and message containing %q", *hit, c.severity, c.contains)
			}
			if strings.ContainsAny(hit.Message, "\n\r") || strings.Contains(strings.ToLower(hit.Message), "cl"+"aude") {
				t.Errorf("message not one neutral line: %q", hit.Message)
			}
			covered[c.rule] = true
		})
	}
	for _, r := range domainRules {
		if !covered[r] {
			t.Errorf("rule %s has no failing test case", r)
		}
	}
}

// domainRules are the rules emitted by pure domain code; the loader-only
// rules (schema, paths, sizes, layout) are tested in fsstore.
var domainRules = []string{
	"unknown-dependency", "dependency-cycle", "duplicate-skill", "duplicate-output", "duplicate-stage",
	"invalid-name", "no-stages", "bad-approval", "unknown-protocol", "unproduced-input", "unused-approval",
	"short-instructions", "undeclared-input", "no-human-gate", "secret-like", "base-skipped",
}

func TestLintPassingCases(t *testing.T) {
	cases := map[string]func(in *LintInput){
		"terminal approval is a sign-off": func(in *LintInput) {
			stageOf(in, "three").Approval = ApprovalAfter
		},
		"30 words is enough": func(in *LintInput) {
			stageOf(in, "two").Instructions = strings.TrimSpace(strings.Repeat("word ", 29)) + " checkpoint"
		},
		"own output and declared inputs may be mentioned": func(in *LintInput) {
			stageOf(in, "two").Instructions = longText + " Write two.md from one.md and ticket.md. See README.md."
		},
		"a stage may re-read its own output": func(in *LintInput) {
			stageOf(in, "two").Inputs = append(stageOf(in, "two").Inputs, "two.md")
		},
		"mentioning a later stage's output is not a read": func(in *LintInput) {
			stageOf(in, "one").Instructions = longText + " The next stage writes two.md from this."
		},
		"placeholders are not secrets": func(in *LintInput) {
			stageOf(in, "two").Instructions = longText + "\ntoken=<your-token>\nAPI_KEY=$API_KEY\nNever paste a password here.\ntoken: ticket.md\n"
		},
		"a checkpoint mention replaces the approval gate": func(in *LintInput) {
			stageOf(in, "one").Approval = ApprovalNone
			stageOf(in, "two").DependsOn = []Dependency{{Stage: "one"}}
		},
		"failed stage hides dependent rules": func(in *LintInput) {
			in.Failed = []string{"ghost"}
			in.Loaded.Def.Stages = append(in.Loaded.Def.Stages, "ghost")
			stageOf(in, "three").DependsOn = append(stageOf(in, "three").DependsOn, Dependency{Stage: "ghost"})
			stageOf(in, "three").Inputs = append(stageOf(in, "three").Inputs, "ghost.md")
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := cleanInput()
			mutate(&in)
			if got := Lint(in); len(got) != 0 {
				t.Errorf("unexpected findings: %+v", got)
			}
		})
	}
}

func TestLintSecretMessageHidesMatch(t *testing.T) {
	in := cleanInput()
	tok := "ghp_" + strings.Repeat("Zz9", 12)
	stageOf(&in, "two").Instructions = longText + "\n" + tok
	for _, f := range Lint(in) {
		if strings.Contains(f.Message, tok) || strings.Contains(f.Message, "Zz9") {
			t.Fatalf("message repeats the secret: %q", f.Message)
		}
	}
}

func TestLintOrderIsDeterministic(t *testing.T) {
	in := cleanInput()
	stageOf(&in, "three").Instructions = ""
	stageOf(&in, "one").Instructions = ""
	stageOf(&in, "two").Inputs = []string{"nope.md"}
	in.Loaded.Def.Protocols = []string{"x"}
	in.Prior = []Finding{{Rule: "schema", Severity: SeverityError, Stage: "two", Message: "bad\nfield"}}
	want := Lint(in)
	if len(want) < 5 {
		t.Fatalf("expected several findings, got %+v", want)
	}
	if want[0].Stage != "" {
		t.Errorf("workflow-level finding should come first: %+v", want[0])
	}
	var stages []string
	for _, f := range want {
		stages = append(stages, f.Stage)
		if strings.Contains(f.Message, "\n") {
			t.Errorf("multi-line message %q", f.Message)
		}
	}
	if !slices.IsSortedFunc(stages, func(a, b string) int {
		order := map[string]int{"": -1, "one": 0, "two": 1, "three": 2}
		return order[a] - order[b]
	}) {
		t.Errorf("not in stage order: %v", stages)
	}
	// Shuffle the stage slice and the prior findings.
	slices.Reverse(in.Loaded.Stages)
	if got := Lint(in); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("order depends on input order:\n%v\n%v", got, want)
	}
	// Findings marshal with the documented JSON field names.
	b, _ := json.Marshal(want[0])
	for _, k := range []string{`"rule"`, `"severity"`, `"stage"`, `"message"`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("json %s lacks %s", b, k)
		}
	}
}

func TestLintBrokenReportsOnlyPrior(t *testing.T) {
	in := cleanInput()
	in.Broken = true
	in.Loaded = Loaded{}
	in.Prior = []Finding{{Rule: "schema", Severity: SeverityError, Message: "workflow.yaml is not valid YAML"}}
	if got := Lint(in); len(got) != 1 || got[0].Rule != "schema" {
		t.Errorf("got %+v", got)
	}
}

func TestLintExtendsRunsLocalRulesOnly(t *testing.T) {
	in := LintInput{Loaded: Loaded{Def: Def{ID: "bug-fix", Extends: "global:bug-fix", Overrides: &Overrides{
		Stages: map[string]StageOverride{"context": {Instructions: &InstructionsOverride{Mode: "append", File: "extra.md", Text: "key = AKIA" + strings.Repeat("A", 16)}}},
	}}}}
	got := Lint(in)
	if r := rules(got); !slices.Equal(r, []string{"base-skipped", "secret-like"}) && !slices.Equal(r, []string{"secret-like", "base-skipped"}) {
		t.Errorf("rules %v", r)
	}
	for _, f := range got {
		if f.Severity == SeverityError {
			t.Errorf("error for an override: %+v", f)
		}
	}
}

// Lint's errors and Validate agree on what is rejected.
func TestLintAgreesWithValidate(t *testing.T) {
	mutations := map[string]func(l *Loaded){
		"ok":                 func(l *Loaded) {},
		"cycle":              func(l *Loaded) { l.Stages[0].DependsOn = []Dependency{{Stage: "review"}} },
		"missing stage":      func(l *Loaded) { l.Stages[1].DependsOn = []Dependency{{Stage: "nope"}} },
		"output of both":     func(l *Loaded) { l.Stages[3].Outputs = []string{"plan.md"} },
		"duplicate skill":    func(l *Loaded) { l.Stages[3].Skill = "plan" },
		"invalid skill name": func(l *Loaded) { l.Stages[0].Skill = "Research!" },
		"invalid artifact":   func(l *Loaded) { l.Stages[0].Outputs = []string{"../x.md"} },
		"has no approval":    func(l *Loaded) { l.Stages[1].Approval = ApprovalNone },
		"approval no output": func(l *Loaded) { l.Stages[1].Outputs = nil },
		"bad requires":       func(l *Loaded) { l.Stages[1].DependsOn[0].Requires = "later" },
		"invalid id":         func(l *Loaded) { l.Def.ID = "Bad ID" },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			l := base()
			mutate(l)
			_, verr := Resolve(l, nil)
			// Resolve also fails on protocols; base() has none.
			in := LintInput{Loaded: *l, Protocols: map[string]bool{}}
			hasErr := false
			for _, f := range Lint(in) {
				if f.Severity == SeverityError {
					hasErr = true
				}
			}
			if hasErr != (verr != nil) {
				t.Errorf("Validate error=%v, lint has error=%v", verr, hasErr)
			}
		})
	}
}

func TestLintMessagesAreSafeToPrint(t *testing.T) {
	in := cleanInput()
	in.Prior = []Finding{{Rule: "schema", Severity: SeverityError, Stage: "tw\x1bo", Message: "bad \x1b[31mred\x1b[0m\r\nnext \u202eevil\x7f"}}
	for _, f := range Lint(in) {
		for _, s := range []string{f.Rule, f.Stage, f.Message} {
			for _, r := range s {
				if r == '\u202e' || r == 0x1b || r == 0x7f || r == '\r' || r == '\n' {
					t.Errorf("unsafe character %q in %+v", r, f)
				}
			}
		}
	}
	got := Lint(in)
	if len(got) != 1 || got[0].Message != "bad ?[31mred?[0m next ?evil?" {
		t.Errorf("got %+v", got)
	}
}
