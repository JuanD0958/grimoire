package workflow

import "testing"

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
	if CheckNewID(CreatorID, nil) == nil {
		t.Error("creator id must be refused even without a built-in set")
	}
}
