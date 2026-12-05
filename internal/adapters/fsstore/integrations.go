package fsstore

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// SchemaIntegrations is the schema name for integrations.yaml.
const SchemaIntegrations = "integrations"

var (
	_ ports.IntegrationStore = (*Home)(nil)
	_ ports.TicketCache      = (*Home)(nil)
)

// IntegrationsPath is ~/.grimoire/config/integrations.yaml.
func (h *Home) IntegrationsPath() string { return filepath.Join(h.Root, "config", "integrations.yaml") }

// SecretsPath is ~/.grimoire/secrets.yaml (kept out of config/, ADR-0012).
func (h *Home) SecretsPath() string { return filepath.Join(h.Root, "secrets.yaml") }

// LoadIntegrations implements ports.IntegrationStore.
func (h *Home) LoadIntegrations() (integration.Config, error) {
	c := integration.Config{Version: integration.Version}
	err := ReadYAML(h.IntegrationsPath(), SchemaIntegrations, &c)
	if errors.Is(err, fs.ErrNotExist) {
		return integration.Config{Version: integration.Version}, nil
	}
	return c, err
}

// SaveIntegrations implements ports.IntegrationStore.
func (h *Home) SaveIntegrations(c integration.Config) error {
	if c.Version == 0 {
		c.Version = integration.Version
	}
	if c.Jira == nil {
		c.Jira = []integration.Jira{}
	}
	return WriteYAML(h.IntegrationsPath(), SchemaIntegrations, c, 0o600)
}

// SaveProject implements ports.EnvironmentStore (comments preserved, Q-08).
func (h *Home) SaveProject(repo string, p environment.ProjectConfig) error {
	path, err := SafeJoin(projectRoot(repo), "project.yaml")
	if err != nil {
		return err
	}
	return WriteYAML(path, SchemaProject, p, 0o644)
}

// WriteArtifact implements ports.TaskStore.
func (h *Home) WriteArtifact(repo, key, name, content string) error {
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return err
	}
	p, err := SafeJoin(dir, name)
	if err != nil {
		return err
	}
	return WriteFileAtomic(p, []byte(content), 0o644)
}

// ReadArtifact implements ports.TaskStore.
func (h *Home) ReadArtifact(repo, key, name string) ([]byte, error) {
	dir, err := h.TaskDir(repo, key)
	if err != nil {
		return nil, err
	}
	p, err := SafeJoin(dir, name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

type ticketCacheFile struct {
	FetchedAt time.Time       `json:"fetched_at"`
	Tickets   []ticket.Ticket `json:"tickets"`
}

func (h *Home) ticketCachePath(key string) (string, error) {
	sum := sha256.Sum256([]byte(key))
	return SafeJoin(h.Root, "cache", "tickets", hex.EncodeToString(sum[:8])+".json")
}

// LoadTickets implements ports.TicketCache.
func (h *Home) LoadTickets(key string) ([]ticket.Ticket, time.Time, bool) {
	p, err := h.ticketCachePath(key)
	if err != nil {
		return nil, time.Time{}, false
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, time.Time{}, false
	}
	var f ticketCacheFile
	if json.Unmarshal(data, &f) != nil {
		return nil, time.Time{}, false
	}
	return f.Tickets, f.FetchedAt, true
}

// SaveTickets implements ports.TicketCache.
func (h *Home) SaveTickets(key string, tickets []ticket.Ticket, at time.Time) error {
	p, err := h.ticketCachePath(key)
	if err != nil {
		return err
	}
	data, err := json.Marshal(ticketCacheFile{FetchedAt: at, Tickets: tickets})
	if err != nil {
		return err
	}
	return WriteFileAtomic(p, data, 0o600)
}
