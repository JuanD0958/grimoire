package workflow

import (
	"strings"
	"testing"
	"time"
)

func base() *Loaded {
	return &Loaded{Source: Global, Def: Def{Version: 1, ID: "software-development", Name: "SD", Stages: []string{"research", "planning", "implementation", "review", "feedback"}},
		Stages: []Stage{
			{ID: "research", Name: "Research", Skill: "research", Outputs: []string{"research.md"}, Instructions: "Investigate.\n"},
			{ID: "planning", Name: "Planning", Skill: "plan", DependsOn: []Dependency{{Stage: "research"}}, Inputs: []string{"research.md"}, Outputs: []string{"plan.md"}, Approval: ApprovalAfter},
			{ID: "implementation", Name: "Implementation", Skill: "implement-plan", DependsOn: []Dependency{{Stage: "planning", Requires: RequiresApproved}}, Outputs: []string{"implementation.md"}, Instructions: "Implement.\n"},
			{ID: "review", Name: "Review", Skill: "review", DependsOn: []Dependency{{Stage: "implementation"}}, Outputs: []string{"review.md"}},
			{ID: "feedback", Name: "Feedback", Skill: "address-feedback", DependsOn: []Dependency{{Stage: "review"}}, Outputs: []string{"feedback.md"}, Optional: true},
		}}
}

func TestResolveGlobal(t *testing.T) {
	e, err := Resolve(base(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(e.Stages) != 5 || e.Provenance["planning.approval"] != Global || !strings.HasPrefix(e.Hash, "sha256:") {
		t.Errorf("%+v", e)
	}
	e2, _ := Resolve(base(), nil)
	if e.Hash != e2.Hash {
		t.Error("hash not deterministic")
	}
}

func TestResolveOverrides(t *testing.T) {
	approval := ApprovalAfter
	local := &Loaded{Source: Local, Def: Def{ID: "software-development", Extends: "global:software-development", Overrides: &Overrides{
		Stages: map[string]StageOverride{
			"implementation": {Instructions: &InstructionsOverride{Mode: "append", Text: "Run make lint.\n"}},
			"review":         {Approval: &approval},
		},
		AddStages:    []AddStage{{After: "review", Stage: Stage{ID: "security-review", Name: "Security", Skill: "security-review", DependsOn: []Dependency{{Stage: "review"}}, Outputs: []string{"security.md"}}}},
		RemoveStages: []string{"feedback"},
	}}}
	b := base()
	e, err := Resolve(b, local)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, s := range e.Stages {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "research,planning,implementation,review,security-review" {
		t.Errorf("order %v", ids)
	}
	impl, _ := e.Stage("implementation")
	if impl.Instructions != "Implement.\n\nRun make lint.\n" {
		t.Errorf("append: %q", impl.Instructions)
	}
	if e.Provenance["implementation.instructions"] != Local || e.Provenance["implementation.outputs"] != Global ||
		e.Provenance["review.approval"] != Local || e.Provenance["security-review"] != Local || e.Source != Local {
		t.Errorf("provenance %v", e.Provenance)
	}
	g, _ := Resolve(base(), nil)
	if g.Hash == e.Hash {
		t.Error("override didn't change hash")
	}
	// Global stages untouched by the merge.
	if b.Stages[2].Instructions != "Implement.\n" || len(b.Stages) != 5 {
		t.Error("base mutated")
	}
}

func TestValidateErrors(t *testing.T) {
	cases := map[string]func(l *Loaded){
		"cycle":              func(l *Loaded) { l.Stages[0].DependsOn = []Dependency{{Stage: "review"}} },
		"missing stage":      func(l *Loaded) { l.Stages[1].DependsOn = []Dependency{{Stage: "nope"}} },
		"output of both":     func(l *Loaded) { l.Stages[3].Outputs = []string{"plan.md"} },
		"duplicate skill":    func(l *Loaded) { l.Stages[3].Skill = "plan" },
		"invalid skill name": func(l *Loaded) { l.Stages[0].Skill = "Research!" },
		"invalid artifact":   func(l *Loaded) { l.Stages[0].Outputs = []string{"../x.md"} },
		"has no approval":    func(l *Loaded) { l.Stages[1].Approval = ApprovalNone },
	}
	for want, mutate := range cases {
		l := base()
		mutate(l)
		if _, err := Resolve(l, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	// Removing a stage others depend on breaks validation.
	local := &Loaded{Def: Def{ID: "software-development", Extends: "global:software-development", Overrides: &Overrides{RemoveStages: []string{"review"}}}}
	if _, err := Resolve(base(), local); err == nil || !strings.Contains(err.Error(), "missing stage") {
		t.Errorf("remove dep: %v", err)
	}
	chain := &Loaded{Def: Def{ID: "x", Extends: "local:y"}}
	if _, err := Resolve(base(), chain); err == nil {
		t.Error("local chain accepted")
	}
}

func TestStateMachine(t *testing.T) {
	e, _ := Resolve(base(), nil)
	st := NewTaskState(e)
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

	if ok, why := st.Readiness(e, "implementation"); ok || !strings.Contains(why, "Planning not approved") {
		t.Errorf("gate: %v %q", ok, why)
	}
	if id, ok := st.OnSkillPrompt(e, "research"); !ok || id != "research" || st.State("research").State != InProgress {
		t.Fatal("prompt")
	}
	if ch := st.OnArtifact(e, "research.md", "a"); len(ch) != 1 || st.State("research").State != Done {
		t.Errorf("research done: %v", st.State("research"))
	}
	st.OnSkillPrompt(e, "plan")
	st.OnArtifact(e, "plan.md", "p1")
	if st.State("planning").State != AwaitingApproval {
		t.Fatalf("plan: %v", st.State("planning"))
	}
	if err := st.Approve(e, "research", "u", now, "a"); err == nil {
		t.Error("approved a stage without approval")
	}
	if err := st.Approve(e, "planning", "juan", now, "p1"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := st.Readiness(e, "implementation"); !ok {
		t.Error("implementation should be ready")
	}
	// Artifact changes after approval → stale → gate closes.
	st.OnArtifact(e, "plan.md", "p2")
	if !st.State("planning").Stale {
		t.Error("not stale")
	}
	if ok, why := st.Readiness(e, "implementation"); ok || !strings.Contains(why, "changed after approval") {
		t.Errorf("stale gate: %v %q", ok, why)
	}
	if err := st.Approve(e, "planning", "juan", now, "p2"); err != nil || st.State("planning").Stale {
		t.Errorf("re-approve: %v", err)
	}
	// Reject → in-progress.
	if err := st.Reject(e, "planning"); err != nil || st.State("planning").State != InProgress {
		t.Error("reject")
	}
	if err := st.Skip(e, "review"); err == nil {
		t.Error("skipped non-optional")
	}
	if err := st.Skip(e, "feedback"); err != nil {
		t.Error(err)
	}
	next, ready, _, ok := st.Next(e)
	if !ok || next.ID != "planning" || ready != true {
		t.Errorf("next %s %v", next.ID, ready)
	}
	st.OnArtifact(e, "plan.md", "p3")
	if next, ready, why, _ := st.Next(e); next.ID != "planning" || ready || !strings.Contains(why, "awaiting approval") {
		t.Errorf("awaiting: %s %v %q", next.ID, ready, why)
	}
}

func TestGates(t *testing.T) {
	e, _ := Resolve(base(), nil)
	gates := Gates(e)
	st := NewTaskState(e)
	if ok, why := gates["implement-plan"].Check(st); ok || !strings.Contains(why, "Planning not approved yet") || !strings.Contains(why, "Plan tab") {
		t.Errorf("%v %q", ok, why)
	}
	if ok, _ := gates["research"].Check(st); !ok {
		t.Error("research must not be gated")
	}
	if ok, _ := gates["plan"].Check(st); !ok {
		t.Error("plan's ordering dependency must not block the prompt")
	}
	st.Stages["planning"] = &StageStatus{State: Approved, Approval: &ApprovalRecord{ArtifactSHA256: "x"}}
	if ok, _ := gates["implement-plan"].Check(st); !ok {
		t.Error("approved plan should open gate")
	}
	for in, want := range map[string]string{"/grimoire:plan": "plan", "  /grimoire:implement-plan now": "implement-plan", "/other:x": "", "/grimoire:Bad": ""} {
		got, ok := SkillFromPrompt(in)
		if (want != "") != ok || (ok && got != want) {
			t.Errorf("%q → %q %v", in, got, ok)
		}
	}
}

func TestAdoptCarriesStates(t *testing.T) {
	e, _ := Resolve(base(), nil)
	st := NewTaskState(e)
	st.Stages["research"].State = Done
	local := &Loaded{Def: Def{ID: "software-development", Extends: "global:software-development", Overrides: &Overrides{RemoveStages: []string{"feedback"}}}}
	e2, _ := Resolve(base(), local)
	st.Adopt(e2)
	if st.State("research").State != Done || st.ResolvedHash != e2.Hash {
		t.Error("state not carried")
	}
	if _, ok := st.Stages["feedback"]; ok {
		t.Error("removed stage kept")
	}
}

func TestProtocols(t *testing.T) {
	b := base()
	b.Def.Protocols = []string{"checkpoints", "evidence"}
	b.ProtocolTexts = map[string]string{"checkpoints": "### Checkpoints\nStop and ask.\n", "evidence": "### Evidence\nAsk for queries.\n"}
	e, err := Resolve(b, nil)
	if err != nil || len(e.Protocols) != 2 || e.Provenance["protocol.evidence"] != Global {
		t.Fatalf("%+v %v", e.Protocols, err)
	}
	// A repo-local file replaces the global text and changes the hash.
	local := &Loaded{Def: Def{ID: "software-development", Extends: "global:software-development"},
		ProtocolTexts: map[string]string{"evidence": "### Evidence\nUse the staging replica.\n"}}
	e2, err := Resolve(base2(b), local)
	if err != nil || !strings.Contains(e2.Protocols[1].Text, "staging") || e2.Provenance["protocol.evidence"] != Local || e2.Hash == e.Hash {
		t.Errorf("override %+v %v", e2.Protocols, err)
	}
	// A missing protocol is an error.
	b3 := base()
	b3.Def.Protocols = []string{"nope"}
	if _, err := Resolve(b3, nil); err == nil || !strings.Contains(err.Error(), `protocol "nope" not found`) {
		t.Errorf("missing protocol: %v", err)
	}
}

func base2(b *Loaded) *Loaded { c := *b; return &c }

// A protected base keeps its source; a base without one is global (the hash
// ignores the source, so protected and global content hash alike).
func TestResolveKeepsBaseSource(t *testing.T) {
	b := base()
	b.Source = Protected
	e, err := Resolve(b, nil)
	if err != nil || e.Source != Protected {
		t.Fatalf("source = %q, err = %v", e.Source, err)
	}
	g := base()
	g.Source = ""
	eg, err := Resolve(g, nil)
	if err != nil || eg.Source != Global {
		t.Fatalf("source = %q, err = %v", eg.Source, err)
	}
	if e.Hash != eg.Hash {
		t.Error("source must not change the hash")
	}
}
