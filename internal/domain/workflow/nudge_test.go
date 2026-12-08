package workflow

import "testing"

func nudgeFixture(t *testing.T, withArchive bool) Effective {
	t.Helper()
	b := base()
	b.Def.Stages = []string{"spec", "review", "feedback"}
	b.Stages = []Stage{
		{ID: "spec", Name: "Spec", Skill: "spec", Outputs: []string{"spec.md"}, Approval: ApprovalAfter},
		{ID: "review", Name: "Review", Skill: "review", Outputs: []string{"review.md"}},
		{ID: "feedback", Name: "Feedback", Skill: "address-feedback", DependsOn: []Dependency{{Stage: "review"}}, Optional: true},
	}
	if withArchive {
		b.Def.Stages = append(b.Def.Stages, "archive")
		b.Stages = append(b.Stages, Stage{ID: "archive", Name: "Archive", Skill: "archive", Outputs: []string{"archive.md"}, Optional: true,
			DependsOn: []Dependency{{Stage: "spec", Requires: RequiresApproved}, {Stage: "review"}}})
	}
	e, err := Resolve(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestArchiveNudge(t *testing.T) {
	e := nudgeFixture(t, true)
	set := func(spec, review, archive StageState) TaskState {
		st := NewTaskState(e)
		st.Stages["spec"].State, st.Stages["review"].State, st.Stages["archive"].State = spec, review, archive
		return st
	}
	cases := []struct {
		name     string
		st       TaskState
		atFinish bool
		want     string
	}{
		{"plan tab: pending after review", set(Approved, Done, Pending), false, "Living specs not updated (archive pending)"},
		{"plan tab: skipped after review", set(Approved, Done, Skipped), false, "Living specs not updated (archive skipped)"},
		{"plan tab: review not finished", set(Approved, InProgress, Pending), false, ""},
		{"finish: review not finished still nudges", set(Approved, InProgress, Pending), true, "Living specs not updated (archive pending)"},
		{"finish: skipped", set(Approved, Done, Skipped), true, "Living specs not updated (archive skipped)"},
		{"archive done", set(Approved, Done, Done), true, ""},
		{"archive in progress", set(Approved, Done, InProgress), true, ""},
		{"spec never approved", set(Pending, Done, Pending), true, ""},
		{"spec awaiting approval", set(AwaitingApproval, Done, Pending), true, ""},
	}
	for _, c := range cases {
		got, ok := ArchiveNudge(e, c.st, c.atFinish)
		if got != c.want || ok != (c.want != "") {
			t.Errorf("%s: got %q,%v want %q", c.name, got, ok, c.want)
		}
	}
	// No archive stage: never nudges.
	e2 := nudgeFixture(t, false)
	st := NewTaskState(e2)
	st.Stages["spec"].State = Approved
	if got, ok := ArchiveNudge(e2, st, true); ok || got != "" {
		t.Errorf("workflow without archive nudged: %q", got)
	}
}
