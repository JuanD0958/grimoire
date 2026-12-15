package integrations_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/filesecrets"
	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/legacy"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/integrations"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func setup(t *testing.T) (*integrations.Service, *fsstore.Home, *apptest.FakeJira, string) {
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(base, "old-config.yaml")
	_ = os.WriteFile(old, []byte("jira_base_url: https://acme.atlassian.net\njira_email: me@acme.com\njira_api_token: legacy-token\n"), 0o600)
	fj := &apptest.FakeJira{Token: "good-token"}
	svc := integrations.New(home, filesecrets.New(home.SecretsPath()), fj, legacy.Config{Path: old}, nil)
	return svc, home, fj, base
}

// grepTree reports files under root containing needle.
func grepTree(t *testing.T, root, needle string) []string {
	var hits []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), needle) {
				hits = append(hits, p)
			}
		}
		return nil
	})
	return hits
}

func TestAddJiraStoresTokenOnlyInSecrets(t *testing.T) {
	ctx := context.Background()
	svc, home, _, _ := setup(t)
	if _, err := svc.AddJira(ctx, "work", "acme.atlassian.net", "me@acme.com", "bad-token"); !errors.Is(err, ports.ErrUnauthorized) {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := os.Stat(home.SecretsPath()); !os.IsNotExist(err) {
		t.Error("failed test still wrote secrets")
	}
	acct, err := svc.AddJira(ctx, "work", "acme.atlassian.net", "me@acme.com", "good-token")
	if err != nil || acct != "Test User" {
		t.Fatalf("%q %v", acct, err)
	}
	hits := grepTree(t, home.Root, "good-token")
	if len(hits) != 1 || hits[0] != home.SecretsPath() {
		t.Errorf("token found in %v", hits)
	}
	cfg, _ := svc.List(ctx)
	if j, _ := cfg.FindJira("work"); j.TokenRef != "secrets:jira/work" || j.Site != "https://acme.atlassian.net" {
		t.Errorf("%+v", j)
	}
	if _, err := svc.CheckJira(ctx, "work"); err != nil {
		t.Error(err)
	}
	// Loosened permissions are refused with a fix.
	_ = os.Chmod(home.SecretsPath(), 0o644)
	if _, err := svc.CheckJira(ctx, "work"); err == nil || !strings.Contains(err.Error(), "chmod 600") {
		t.Errorf("0644: %v", err)
	}
	_ = os.Chmod(home.SecretsPath(), 0o600)
	// Rotate and remove.
	if _, err := svc.RotateJira(ctx, "work", "bad"); err == nil {
		t.Error("rotate with bad token")
	}
	if err := svc.RemoveJira(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if hits := grepTree(t, home.Root, "good-token"); len(hits) != 0 {
		t.Errorf("token left after remove: %v", hits)
	}
}

func TestImportLegacy(t *testing.T) {
	ctx := context.Background()
	svc, home, fj, base := setup(t)
	j, ok := svc.Legacy()
	if !ok || j.Site != "https://acme.atlassian.net" || j.Email != "me@acme.com" {
		t.Fatalf("%+v %v", j, ok)
	}
	if _, err := svc.ImportLegacy(ctx, "work"); !errors.Is(err, ports.ErrUnauthorized) {
		t.Fatalf("legacy token is wrong for the fake: %v", err)
	}
	fj.Token = "legacy-token"
	if _, err := svc.ImportLegacy(ctx, "work"); err != nil {
		t.Fatal(err)
	}
	if hits := grepTree(t, home.Root, "legacy-token"); len(hits) != 1 {
		t.Errorf("hits %v", hits)
	}
	if b, _ := os.ReadFile(filepath.Join(base, "old-config.yaml")); !strings.Contains(string(b), "legacy-token") {
		t.Error("old config modified")
	}
}

func TestLinearAddImportRotateRemove(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(base, "old-config.yaml")
	_ = os.WriteFile(old, []byte("linear_api_token: good-token\n"), 0o600)
	fj := &apptest.FakeJira{Token: "good-token"}
	svc := integrations.New(home, filesecrets.New(home.SecretsPath()), fj, legacy.Config{Path: old}, nil)

	if _, err := svc.AddLinear(ctx, "personal", "bad-token"); !errors.Is(err, ports.ErrUnauthorized) {
		t.Fatalf("bad key: %v", err)
	}
	if !svc.LegacyLinear() {
		t.Fatal("legacy key not detected")
	}
	if acct, err := svc.ImportLegacyLinear(ctx, "personal"); err != nil || acct != "Test User" {
		t.Fatalf("import: %q %v", acct, err)
	}
	cfg, _ := svc.List(ctx)
	if l, ok := cfg.FindLinear("personal"); !ok || l.TokenRef != "secrets:linear/personal" {
		t.Errorf("config %+v", cfg)
	}
	tr, err := svc.Tracker("linear:personal")
	if err != nil || tr.Name() != "linear" {
		t.Fatalf("tracker %v", err)
	}
	if hits := grepTree(t, home.Root, "good-token"); len(hits) != 1 || hits[0] != home.SecretsPath() {
		t.Errorf("key copies: %v", hits)
	}
	if b, _ := os.ReadFile(old); string(b) != "linear_api_token: good-token\n" {
		t.Error("old config modified")
	}
	if _, err := svc.RotateLinear(ctx, "personal", "bad-token"); err == nil {
		t.Error("rotated to a bad key")
	}
	if acct, err := svc.CheckLinear(ctx, "personal"); err != nil || acct != "Test User" {
		t.Errorf("check %v", err)
	}
	if err := svc.RemoveLinear(ctx, "personal"); err != nil {
		t.Fatal(err)
	}
	if hits := grepTree(t, home.Root, "good-token"); len(hits) != 0 {
		t.Errorf("key left after remove: %v", hits)
	}
	if _, err := svc.Tracker("github:x"); err == nil {
		t.Error("unknown source accepted")
	}
}

func TestGitHubAddCheckRemove(t *testing.T) {
	ctx := context.Background()
	svc, home, fj, _ := setup(t)
	if _, err := svc.AddJira(ctx, "work", "acme.atlassian.net", "me@acme.com", "good-token"); err != nil {
		t.Fatal(err)
	}
	secretsBefore, _ := os.ReadFile(home.SecretsPath())

	fj.GHLoggedOut = true
	if _, err := svc.AddGitHub(ctx, "personal"); !errors.Is(err, ports.ErrUnauthorized) {
		t.Fatalf("logged out: %v", err)
	}
	if cfg, _ := svc.List(ctx); len(cfg.GitHub) != 0 {
		t.Fatal("saved while logged out")
	}
	fj.GHLoggedOut = false
	if _, err := svc.AddGitHub(ctx, "Bad"); err == nil {
		t.Error("invalid id accepted")
	}
	if acct, err := svc.AddGitHub(ctx, "personal"); err != nil || acct != "Test User" {
		t.Fatalf("add: %q %v", acct, err)
	}
	if _, err := svc.AddGitHub(ctx, "personal"); !errors.Is(err, integration.ErrExists) {
		t.Errorf("duplicate: %v", err)
	}
	if tr, err := svc.Tracker("github:personal"); err != nil || tr.Name() != "github" {
		t.Fatalf("tracker %v", err)
	}
	if acct, err := svc.CheckGitHub(ctx, "personal"); err != nil || acct != "Test User" {
		t.Errorf("check %q %v", acct, err)
	}
	fj.GHLoggedOut = true
	if _, err := svc.CheckGitHub(ctx, "personal"); !errors.Is(err, ports.ErrUnauthorized) {
		t.Errorf("check after logout: %v", err)
	}
	if err := svc.RemoveGitHub(ctx, "personal"); err != nil {
		t.Fatal(err)
	}
	if cfg, _ := svc.List(ctx); len(cfg.GitHub) != 0 || len(cfg.Jira) != 1 {
		t.Errorf("after remove %+v", cfg)
	}
	if err := svc.RemoveGitHub(ctx, "personal"); !errors.Is(err, integration.ErrNotFound) {
		t.Errorf("double remove: %v", err)
	}
	if after, _ := os.ReadFile(home.SecretsPath()); string(after) != string(secretsBefore) {
		t.Error("secrets.yaml changed by GitHub add/remove")
	}
}
