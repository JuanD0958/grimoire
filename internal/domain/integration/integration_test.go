package integration

import "testing"

func TestNormalizeSite(t *testing.T) {
	for in, want := range map[string]string{"acme.atlassian.net": "https://acme.atlassian.net", "https://acme.atlassian.net/": "https://acme.atlassian.net", "\tacme.atlassian.net\n": "https://acme.atlassian.net"} {
		if got, err := NormalizeSite(in); err != nil || got != want {
			t.Errorf("%q → %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"http://acme.atlassian.net", "", "a b", "acme.net/path", "user@acme.net"} {
		if _, err := NormalizeSite(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestParseRef(t *testing.T) {
	if r, err := ParseRef("secrets:jira/work"); err != nil || r.Scheme != "secrets" || r.Name != "jira/work" {
		t.Errorf("%+v %v", r, err)
	}
	if r, err := ParseRef("env:GRIMOIRE_JIRA_TOKEN"); err != nil || r.Scheme != "env" {
		t.Errorf("%+v %v", r, err)
	}
	for _, bad := range []string{"jira/work", "secrets:../x", "env:1BAD", "keychain:x", "secrets:"} {
		if _, err := ParseRef(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPutRemove(t *testing.T) {
	var c Config
	if err := c.PutJira(Jira{ID: "work", Site: "https://a"}); err != nil {
		t.Fatal(err)
	}
	_ = c.PutJira(Jira{ID: "work", Site: "https://b"})
	if j, _ := c.FindJira("work"); len(c.Jira) != 1 || j.Site != "https://b" {
		t.Errorf("%+v", c)
	}
	if c.PutJira(Jira{ID: "Bad"}) == nil {
		t.Error("bad id accepted")
	}
	if err := c.RemoveJira("work"); err != nil || len(c.Jira) != 0 {
		t.Error("remove")
	}
	if c.RemoveJira("work") == nil {
		t.Error("double remove")
	}
}
