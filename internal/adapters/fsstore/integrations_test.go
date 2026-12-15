package fsstore

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
)

func TestIntegrationsGitHubRoundTrip(t *testing.T) {
	h := &Home{Root: tempDir(t)}
	if err := os.MkdirAll(filepath.Join(h.Root, "config"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, legacy := range []string{"github: []\n", "github: null\n", ""} {
		if err := os.WriteFile(h.IntegrationsPath(), []byte("version: 1\njira: []\n"+legacy), 0o600); err != nil {
			t.Fatal(err)
		}
		if c, err := h.LoadIntegrations(); err != nil || len(c.GitHub) != 0 {
			t.Fatalf("legacy %q: %+v %v", legacy, c, err)
		}
	}
	c := integration.Config{}
	if err := c.PutGitHub(integration.GitHub{ID: "personal"}); err != nil {
		t.Fatal(err)
	}
	if err := h.SaveIntegrations(c); err != nil {
		t.Fatal(err)
	}
	got, err := h.LoadIntegrations()
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := got.FindGitHub("personal"); !ok || g.ID != "personal" {
		t.Errorf("%+v", got)
	}
	if err := ValidateYAML(SchemaIntegrations, []byte("version: 1\ngithub:\n  - id: personal\n    token_ref: secrets:x\n")); err == nil {
		t.Error("github entry with a token_ref accepted")
	}
	if err := ValidateYAML(SchemaIntegrations, []byte("version: 1\ngithub:\n  - id: Bad\n")); err == nil {
		t.Error("invalid github id accepted")
	}
}
