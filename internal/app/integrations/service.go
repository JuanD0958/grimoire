// Package integrations manages native tracker integrations (Jira in M3):
// add with a connectivity test, rotate, remove, and one-time import from an
// older Grimoire config. Tokens only go through ports.Secrets (ADR-0012).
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

// Tracker resolves a ticket source ("jira:work") into a client.
func (s *Service) Tracker(source string) (ports.Tracker, error) {
	kind, id, ok := integration.ParseTicketSource(source)
	if !ok {
		return nil, fmt.Errorf("invalid ticket source %q", source)
	}
	if kind != "jira" {
		return nil, fmt.Errorf("ticket source %q isn't supported yet (Jira only until M6)", kind)
	}
	cfg, err := s.store.LoadIntegrations()
	if err != nil {
		return nil, err
	}
	j, ok := cfg.FindJira(id)
	if !ok {
		return nil, fmt.Errorf("%w: %s", integration.ErrNotFound, source)
	}
	token, err := s.secrets.Get(j.TokenRef)
	if err != nil {
		return nil, err
	}
	return s.trackers.Jira(j, token), nil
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
