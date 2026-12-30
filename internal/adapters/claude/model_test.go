package claude

import "testing"

func TestConfiguredModel(t *testing.T) { // R12.S5
	cases := []struct {
		args []string
		want string
	}{
		{nil, ""},
		{[]string{"--permission-mode", "acceptEdits"}, ""},
		{[]string{"--model", "haiku"}, "haiku"},
		{[]string{"--model=sonnet", "--x"}, "sonnet"},
		{[]string{"--model", "a", "--model", "b"}, "b"},
		{[]string{"--model"}, ""},
	}
	for _, c := range cases {
		if got := ConfiguredModel(c.args); got != c.want {
			t.Errorf("%v: %q, want %q", c.args, got, c.want)
		}
	}
}
