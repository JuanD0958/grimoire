package workflow

import (
	"errors"
	"strings"
	"testing"
)

func TestCheckNewID(t *testing.T) {
	builtin := []string{"bug-fix", "ticket-triage"}
	cases := []struct {
		id string
		ok bool
	}{
		{"hotfix-lite", true},
		{"a", true},
		{"bug-fix", false},
		{"ticket-triage", false},
		{CreatorID, false},
		{AuditorID, false},
		{"", false},
		{"_protocols", false},
		{"Hotfix", false},
		{"1fix", false},
		{"my_flow", false},
		{"a b", false},
		{"../x", false},
	}
	for _, c := range cases {
		err := CheckNewID(c.id, builtin)
		if (err == nil) != c.ok {
			t.Errorf("CheckNewID(%q) = %v, want ok=%v", c.id, err, c.ok)
		}
	}
	for _, id := range ProtectedIDs() {
		if CheckNewID(id, nil) == nil {
			t.Errorf("protected id %s must be refused even without a built-in set", id)
		}
	}
}

func TestProtectedIDs(t *testing.T) {
	if !IsProtected(CreatorID) || IsProtected("software-development") || IsProtected("") {
		t.Error("IsProtected")
	}
	if err := ProtectedError(CreatorID); !errors.Is(err, ErrProtected) || !strings.Contains(err.Error(), CreatorID) {
		t.Errorf("ProtectedError = %v", err)
	}
	// ProtectedIDs hands out a fresh slice: callers can't change the list.
	ProtectedIDs()[0] = "x"
	if !IsProtected(CreatorID) {
		t.Error("ProtectedIDs result is shared")
	}
}
