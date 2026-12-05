package legacy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacy(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.yaml")
	_ = os.WriteFile(p, []byte("repositories: []\njira_base_url: https://acme.atlassian.net\njira_email: me@acme.com\njira_api_token: ' tok '\nlinear_api_token: lin\n"), 0o600)
	j, ok := Config{Path: p}.Jira()
	if !ok || j.Site != "https://acme.atlassian.net" || j.Email != "me@acme.com" || !j.HasToken {
		t.Errorf("%+v %v", j, ok)
	}
	if tok, err := (Config{Path: p}).JiraToken(); err != nil || tok != "tok" {
		t.Errorf("%q %v", tok, err)
	}
	if tok, err := (Config{Path: p}).LinearToken(); err != nil || tok != "lin" || !(Config{Path: p}).HasLinear() {
		t.Errorf("linear %q %v", tok, err)
	}
	if _, ok := (Config{Path: "/nope"}).Jira(); ok {
		t.Error("missing file")
	}
}
