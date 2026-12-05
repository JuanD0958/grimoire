package task

import "testing"

func TestValidKey(t *testing.T) {
	for _, k := range []string{"ESM-123", "LOCAL-1", "A_B2-9"} {
		if !ValidKey(k) {
			t.Errorf("%q should be valid", k)
		}
	}
	for _, k := range []string{"esm-1", "ESM", "ESM-", "../ESM-1", "ESM-1/x", "1ESM-2", ""} {
		if ValidKey(k) {
			t.Errorf("%q should be invalid", k)
		}
	}
}

func TestBranchName(t *testing.T) {
	cases := []struct{ prefix, key, title, want string }{
		{"feat/", "ESM-123", "Add retry policy to outbound webhooks!", "feat/esm-123-add-retry-policy-to-outbound-webhooks"},
		{"task/", "LOCAL-1", "", "task/local-1"},
		{"task/", "LOCAL-2", "Ünïcode 日本 title", "task/local-2-n-code-title"},
		{"fix/", "X-1", "a very long title that goes on and on beyond forty characters", "fix/x-1-a-very-long-title-that-goes-on-and-on-be"},
	}
	for _, c := range cases {
		if got := BranchName(c.prefix, c.key, c.title); got != c.want {
			t.Errorf("BranchName(%q) = %q, want %q", c.title, got, c.want)
		}
	}
}

func TestNextLocalKey(t *testing.T) {
	if got := NextLocalKey(nil); got != "LOCAL-1" {
		t.Error(got)
	}
	if got := NextLocalKey([]string{"ESM-9", "LOCAL-3", "LOCAL-10"}); got != "LOCAL-11" {
		t.Error(got)
	}
}
