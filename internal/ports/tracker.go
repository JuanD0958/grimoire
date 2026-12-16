package ports

import (
	"context"
	"errors"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
)

// Tracker errors adapters wrap so the app can react (rotate token, go stale).
var (
	ErrUnauthorized   = errors.New("tracker rejected the credentials")
	ErrUnavailable    = errors.New("tracker unreachable")
	ErrTicketNotFound = errors.New("ticket not found")
)

// TicketQuery selects assigned tickets.
type TicketQuery struct {
	Projects []string
	Extra    string // extra filter (JQL for Jira), ANDed
	Limit    int
	// AllAssignees lists every unfinished ticket, not only the viewer's.
	AllAssignees bool
}

// TrackerProject is a project/team in a tracker. Selected marks the projects
// a picker starts with ticked.
type TrackerProject struct {
	Key, Name string
	Selected  bool
}

// Tracker is a ticket tracker client (Jira, Linear, GitHub).
type Tracker interface {
	Name() string
	// Test checks connectivity and credentials; it returns the account name.
	Test(ctx context.Context) (account string, err error)
	ListAssigned(ctx context.Context, q TicketQuery) ([]ticket.Ticket, error)
	// Get fetches one ticket. projects are the environment's bound tracker
	// projects; trackers whose keys don't name their project (GitHub) use
	// them to resolve the key, the others ignore them.
	Get(ctx context.Context, key string, projects []string) (ticket.Ticket, error)
	Projects(ctx context.Context) ([]TrackerProject, error)
}

// TrackerFactory builds tracker clients from integration config + token.
type TrackerFactory interface {
	Jira(cfg integration.Jira, token string) Tracker
	Linear(cfg integration.Linear, token string) Tracker
	// GitHub builds a client that authenticates through the GitHub CLI.
	GitHub(cfg integration.GitHub) Tracker
}

// Secrets resolves secret references (ADR-0012): "secrets:<name>" from
// ~/.grimoire/secrets.yaml (0600, refused if wider) or "env:<VAR>".
type Secrets interface {
	Get(ref string) (string, error)
	Set(ref, value string) error
	Delete(ref string) error
}

// IntegrationStore persists ~/.grimoire/config/integrations.yaml.
type IntegrationStore interface {
	LoadIntegrations() (integration.Config, error)
	SaveIntegrations(integration.Config) error
}

// TicketCache stores ticket lists for offline/stale display.
type TicketCache interface {
	LoadTickets(key string) ([]ticket.Ticket, time.Time, bool)
	SaveTickets(key string, tickets []ticket.Ticket, at time.Time) error
}

// LegacyJira is Jira config found in an older Grimoire config file.
type LegacyJira struct {
	Site, Email string
	HasToken    bool
}

// LegacyConfig reads credentials from an older Grimoire config file. The
// token is only handed to the app for import, never displayed.
type LegacyConfig interface {
	Jira() (LegacyJira, bool)
	JiraToken() (string, error)
	// HasLinear reports a Linear API key in the old config.
	HasLinear() bool
	LinearToken() (string, error)
}

// Browser opens URLs in the user's browser.
type Browser interface {
	Open(url string) error
}
