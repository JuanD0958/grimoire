// Package integrations manages native tracker integrations (Jira, Linear,
// GitHub): add with a connectivity test, rotate, remove, and one-time import
// from an older Grimoire config. Tokens only go through ports.Secrets
// (ADR-0012); GitHub uses the code host CLI's login and stores no token.
package integrations

import (
	"context"
	"errors"
	"fmt"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// TokenPageURL is where Atlassian users create API tokens.
const TokenPageURL = "https://id.atlassian.com/manage-profile/security/api-tokens"

// LinearKeyPageURL is where Linear users create personal API keys.
const LinearKeyPageURL = "https://linear.app/settings/account/security"

// Service implements integration use cases.
type Service struct {
	store    ports.IntegrationStore
	secrets  ports.Secrets
	trackers ports.TrackerFactory
	legacy   ports.LegacyConfig
	browser  ports.Browser
}

// New builds a Service. legacy and browser may be nil.
func New(store ports.IntegrationStore, secrets ports.Secrets, trackers ports.TrackerFactory, legacy ports.LegacyConfig, browser ports.Browser) *Service {
	return &Service{store: store, secrets: secrets, trackers: trackers, legacy: legacy, browser: browser}
}

// List returns integrations.yaml.
func (s *Service) List(ctx context.Context) (integration.Config, error) {
	return s.store.LoadIntegrations()
}

// TestJira checks credentials that aren't saved yet; returns the account name.
func (s *Service) TestJira(ctx context.Context, site, email, token string) (string, error) {
	site, err := integration.NormalizeSite(site)
	if err != nil {
		return "", err
	}
	if email == "" || token == "" {
		return "", errors.New("email and API token are required")
	}
	return s.trackers.Jira(integration.Jira{Site: site, Email: email}, token).Test(ctx)
}

// AddJira tests the credentials, stores the token in secrets.yaml and the
// reference in integrations.yaml. Nothing is saved if the test fails.
func (s *Service) AddJira(ctx context.Context, id, site, email, token string) (string, error) {
	if !integration.ValidID(id) {
		return "", fmt.Errorf("invalid integration id %q (lowercase letters, digits, dashes)", id)
	}
	site, err := integration.NormalizeSite(site)
	if err != nil {
		return "", err
	}
	account, err := s.TestJira(ctx, site, email, token)
	if err != nil {
		return "", err
	}
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return "", err
	}
	ref := integration.JiraTokenRef(id)
	if err := s.secrets.Set(ref, token); err != nil {
		return "", err
	}
	if err := cfg.PutJira(integration.Jira{ID: id, Site: site, Email: email, TokenRef: ref}); err != nil {
		return "", err
	}
	return account, s.store.SaveIntegrations(cfg)
}

// RotateJira replaces the token of an existing integration after testing it.
func (s *Service) RotateJira(ctx context.Context, id, token string) (string, error) {
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return "", err
	}
	j, ok := cfg.FindJira(id)
	if !ok {
		return "", fmt.Errorf("%w: jira:%s", integration.ErrNotFound, id)
	}
	account, err := s.TestJira(ctx, j.Site, j.Email, token)
	if err != nil {
		return "", err
	}
	if r, err := integration.ParseRef(j.TokenRef); err != nil || r.Scheme != "secrets" {
		j.TokenRef = integration.JiraTokenRef(id)
		_ = cfg.PutJira(j)
		if err := s.store.SaveIntegrations(cfg); err != nil {
			return "", err
		}
	}
	return account, s.secrets.Set(j.TokenRef, token)
}

// RemoveJira deletes the integration and its stored token.
func (s *Service) RemoveJira(ctx context.Context, id string) error {
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return err
	}
	j, ok := cfg.FindJira(id)
	if !ok {
		return fmt.Errorf("%w: jira:%s", integration.ErrNotFound, id)
	}
	if err := cfg.RemoveJira(id); err != nil {
		return err
	}
	if err := s.store.SaveIntegrations(cfg); err != nil {
		return err
	}
	if r, err := integration.ParseRef(j.TokenRef); err == nil && r.Scheme == "secrets" {
		return s.secrets.Delete(j.TokenRef)
	}
	return nil
}

// CheckJira tests a saved integration; returns the account name.
func (s *Service) CheckJira(ctx context.Context, id string) (string, error) {
	t, err := s.Tracker("jira:" + id)
	if err != nil {
		return "", err
	}
	return t.Test(ctx)
}

// Tracker resolves a ticket source ("jira:work", "linear:personal") into a client.
func (s *Service) Tracker(source string) (ports.Tracker, error) {
	kind, id, ok := integration.ParseTicketSource(source)
	if !ok {
		return nil, fmt.Errorf("invalid ticket source %q", source)
	}
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return nil, err
	}
	switch kind {
	case "jira":
		j, ok := cfg.FindJira(id)
		if !ok {
			return nil, fmt.Errorf("%w: %s", integration.ErrNotFound, source)
		}
		token, err := s.secrets.Get(j.TokenRef)
		if err != nil {
			return nil, err
		}
		return s.trackers.Jira(j, token), nil
	case "linear":
		l, ok := cfg.FindLinear(id)
		if !ok {
			return nil, fmt.Errorf("%w: %s", integration.ErrNotFound, source)
		}
		token, err := s.secrets.Get(l.TokenRef)
		if err != nil {
			return nil, err
		}
		return s.trackers.Linear(l, token), nil
	case "github":
		g, ok := cfg.FindGitHub(id)
		if !ok {
			return nil, fmt.Errorf("%w: %s", integration.ErrNotFound, source)
		}
		return s.trackers.GitHub(g), nil
	}
	return nil, fmt.Errorf("ticket source %q isn't supported (jira, linear or github)", kind)
}

// TestLinear checks a Linear API key that isn't saved yet.
func (s *Service) TestLinear(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", errors.New("a Linear API key is required")
	}
	return s.trackers.Linear(integration.Linear{}, token).Test(ctx)
}

// AddLinear tests the key, stores it in secrets.yaml and the reference in
// integrations.yaml. Nothing is saved if the test fails.
func (s *Service) AddLinear(ctx context.Context, id, token string) (string, error) {
	if !integration.ValidID(id) {
		return "", fmt.Errorf("invalid integration id %q (lowercase letters, digits, dashes)", id)
	}
	account, err := s.TestLinear(ctx, token)
	if err != nil {
		return "", err
	}
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return "", err
	}
	ref := integration.LinearTokenRef(id)
	if err := s.secrets.Set(ref, token); err != nil {
		return "", err
	}
	if err := cfg.PutLinear(integration.Linear{ID: id, TokenRef: ref}); err != nil {
		return "", err
	}
	return account, s.store.SaveIntegrations(cfg)
}

// RotateLinear replaces the key of an existing Linear integration after testing it.
func (s *Service) RotateLinear(ctx context.Context, id, token string) (string, error) {
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return "", err
	}
	l, ok := cfg.FindLinear(id)
	if !ok {
		return "", fmt.Errorf("%w: linear:%s", integration.ErrNotFound, id)
	}
	account, err := s.TestLinear(ctx, token)
	if err != nil {
		return "", err
	}
	if r, err := integration.ParseRef(l.TokenRef); err != nil || r.Scheme != "secrets" {
		l.TokenRef = integration.LinearTokenRef(id)
		_ = cfg.PutLinear(l)
		if err := s.store.SaveIntegrations(cfg); err != nil {
			return "", err
		}
	}
	return account, s.secrets.Set(l.TokenRef, token)
}

// RemoveLinear deletes the integration and its stored key.
func (s *Service) RemoveLinear(ctx context.Context, id string) error {
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return err
	}
	l, ok := cfg.FindLinear(id)
	if !ok {
		return fmt.Errorf("%w: linear:%s", integration.ErrNotFound, id)
	}
	if err := cfg.RemoveLinear(id); err != nil {
		return err
	}
	if err := s.store.SaveIntegrations(cfg); err != nil {
		return err
	}
	if r, err := integration.ParseRef(l.TokenRef); err == nil && r.Scheme == "secrets" {
		return s.secrets.Delete(l.TokenRef)
	}
	return nil
}

// CheckLinear tests a saved Linear integration; returns the account name.
func (s *Service) CheckLinear(ctx context.Context, id string) (string, error) {
	t, err := s.Tracker("linear:" + id)
	if err != nil {
		return "", err
	}
	return t.Test(ctx)
}

// LegacyLinear reports a Linear API key in an older config.
func (s *Service) LegacyLinear() bool {
	return s.legacy != nil && s.legacy.HasLinear()
}

// ImportLegacyLinear imports the older config's Linear key as integration
// id (tested first). The old file is left untouched.
func (s *Service) ImportLegacyLinear(ctx context.Context, id string) (string, error) {
	if !s.LegacyLinear() {
		return "", errors.New("no Linear API key found in the old config")
	}
	token, err := s.legacy.LinearToken()
	if err != nil {
		return "", err
	}
	return s.AddLinear(ctx, id, token)
}

// OpenLinearKeyPage opens Linear's API key settings in the browser.
func (s *Service) OpenLinearKeyPage() error {
	if s.browser == nil {
		return errors.New("no browser available")
	}
	return s.browser.Open(LinearKeyPageURL)
}

// Legacy reports Jira credentials found in an older config (no token).
func (s *Service) Legacy() (ports.LegacyJira, bool) {
	if s.legacy == nil {
		return ports.LegacyJira{}, false
	}
	j, ok := s.legacy.Jira()
	return j, ok && j.HasToken
}

// ImportLegacy imports the older config's Jira credentials as integration id
// (tested first). The old file is left untouched.
func (s *Service) ImportLegacy(ctx context.Context, id string) (string, error) {
	j, ok := s.Legacy()
	if !ok {
		return "", errors.New("no Jira credentials found in the old config")
	}
	token, err := s.legacy.JiraToken()
	if err != nil {
		return "", err
	}
	return s.AddJira(ctx, id, j.Site, j.Email, token)
}

// OpenTokenPage opens the Atlassian API token page in the browser.
func (s *Service) OpenTokenPage() error {
	if s.browser == nil {
		return errors.New("no browser available")
	}
	return s.browser.Open(TokenPageURL)
}

// TestGitHub checks that the GitHub CLI is installed and logged in; returns
// the login.
func (s *Service) TestGitHub(ctx context.Context) (string, error) {
	return s.trackers.GitHub(integration.GitHub{}).Test(ctx)
}

// AddGitHub tests the GitHub CLI login and saves the integration. Nothing is
// saved if the test fails or the id is taken. No secret is stored.
func (s *Service) AddGitHub(ctx context.Context, id string) (string, error) {
	if !integration.ValidID(id) {
		return "", fmt.Errorf("invalid integration id %q (lowercase letters, digits, dashes)", id)
	}
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return "", err
	}
	if _, ok := cfg.FindGitHub(id); ok {
		return "", fmt.Errorf("%w: github:%s", integration.ErrExists, id)
	}
	account, err := s.TestGitHub(ctx)
	if err != nil {
		return "", err
	}
	if err := cfg.PutGitHub(integration.GitHub{ID: id}); err != nil {
		return "", err
	}
	return account, s.store.SaveIntegrations(cfg)
}

// CheckGitHub tests a saved GitHub integration; returns the login.
func (s *Service) CheckGitHub(ctx context.Context, id string) (string, error) {
	t, err := s.Tracker("github:" + id)
	if err != nil {
		return "", err
	}
	return t.Test(ctx)
}

// RemoveGitHub deletes the integration. It has no secret to delete.
func (s *Service) RemoveGitHub(ctx context.Context, id string) error {
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return err
	}
	if err := cfg.RemoveGitHub(id); err != nil {
		return err
	}
	return s.store.SaveIntegrations(cfg)
}
