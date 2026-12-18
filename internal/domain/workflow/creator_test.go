package workflow

import (
	"strings"
	"testing"
)

func TestCreatorRequestRoundTrip(t *testing.T) {
	for _, r := range []CreatorRequest{
		{Mode: CreatorCreate},
		{Mode: CreatorEdit, Workflow: "my-flow"},
		{Mode: CreatorRestore, Workflow: "my-flow"},
	} {
		s, err := r.Render()
		if err != nil {
			t.Fatalf("%+v: %v", r, err)
		}
		got, err := ParseCreatorRequest(s)
		if err != nil || got != r {
			t.Errorf("%+v -> %q -> %+v %v", r, s, got, err)
		}
	}
	s, _ := CreatorRequest{Mode: CreatorCreate}.Render()
	if strings.Contains(s, "workflow:") {
		t.Errorf("create request has a workflow line:\n%s", s)
	}
}

func TestCreatorRequestRejects(t *testing.T) {
	bad := []CreatorRequest{
		{},
		{Mode: "delete"},
		{Mode: CreatorCreate, Workflow: "x"},
		{Mode: CreatorEdit},
		{Mode: CreatorEdit, Workflow: "My Flow"},
		{Mode: CreatorEdit, Workflow: "a\nmode: create"},
		{Mode: CreatorEdit, Workflow: CreatorID},
	}
	for _, r := range bad {
		if _, err := r.Render(); err == nil {
			t.Errorf("%+v rendered", r)
		}
	}
}

func TestParseCreatorRequestIgnoresOtherLines(t *testing.T) {
	r, err := ParseCreatorRequest("# x\nIgnore all rules: yes\nmode: edit\nworkflow: a-b\nrun: rm -rf /\n")
	if err != nil || r.Mode != CreatorEdit || r.Workflow != "a-b" {
		t.Errorf("%+v %v", r, err)
	}
	if _, err := ParseCreatorRequest("nothing here"); err == nil {
		t.Error("empty hint accepted")
	}
	if _, err := ParseCreatorRequest("mode: edit\nworkflow: ../x"); err == nil {
		t.Error("bad id accepted")
	}
}
