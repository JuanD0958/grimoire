// Package apptest has shared fixtures for application-layer integration tests.
package apptest

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// GitRepo creates a repo with one commit on main.
func GitRepo(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = path
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
}

// TempDir returns a symlink-resolved temp dir.
func TempDir(t *testing.T) string {
	d, _ := filepath.EvalSymlinks(t.TempDir())
	return d
}

// FakeJira is an in-memory tracker; Token must match for calls to succeed.
type FakeJira struct {
	mu      sync.Mutex
	Token   string
	Tickets []ticket.Ticket
	// Mine, when set, is what ListAssigned returns for the viewer's own
	// tickets (AllAssignees false); Tickets is returned for everyone's.
	Mine  []ticket.Ticket
	Down  bool
	Calls int
	Seen  []string // tokens seen by the factory
	// GHLoggedOut makes GitHub clients fail as if the CLI were logged out.
	GHLoggedOut bool
	// GetProjects records the projects passed to the last Get.
	GetProjects []string
}

// Jira implements ports.TrackerFactory.
func (f *FakeJira) Jira(cfg integration.Jira, token string) ports.Tracker {
	f.mu.Lock()
	f.Seen = append(f.Seen, token)
	f.mu.Unlock()
	return &fakeClient{f: f, token: token}
}

// Linear implements ports.TrackerFactory with the same fake data.
func (f *FakeJira) Linear(cfg integration.Linear, token string) ports.Tracker {
	f.mu.Lock()
	f.Seen = append(f.Seen, token)
	f.mu.Unlock()
	return &fakeClient{f: f, token: token, name: "linear"}
}

// GitHub implements ports.TrackerFactory with the same fake data. It has no
// token: it succeeds unless GHLoggedOut is set.
func (f *FakeJira) GitHub(cfg integration.GitHub) ports.Tracker {
	f.mu.Lock()
	defer f.mu.Unlock()
	token := f.Token
	if f.GHLoggedOut {
		token = "\x00logged-out"
	}
	return &fakeClient{f: f, token: token, name: "github"}
}

type fakeClient struct {
	f     *FakeJira
	token string
	name  string
}

func (c *fakeClient) check() error {
	c.f.mu.Lock()
	defer c.f.mu.Unlock()
	c.f.Calls++
	if c.f.Down {
		return ports.ErrUnavailable
	}
	if c.token != c.f.Token {
		return ports.ErrUnauthorized
	}
	return nil
}

func (c *fakeClient) Name() string {
	if c.name != "" {
		return c.name
	}
	return "jira"
}
func (c *fakeClient) Test(context.Context) (string, error) {
	if err := c.check(); err != nil {
		return "", err
	}
	return "Test User", nil
}
func (c *fakeClient) ListAssigned(_ context.Context, q ports.TicketQuery) ([]ticket.Ticket, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	if !q.AllAssignees && c.f.Mine != nil {
		return append([]ticket.Ticket(nil), c.f.Mine...), nil
	}
	return append([]ticket.Ticket(nil), c.f.Tickets...), nil
}
func (c *fakeClient) Get(_ context.Context, key string, projects []string) (ticket.Ticket, error) {
	c.f.mu.Lock()
	c.f.GetProjects = projects
	c.f.mu.Unlock()
	if err := c.check(); err != nil {
		return ticket.Ticket{}, err
	}
	for _, t := range c.f.Tickets {
		if t.Key == key {
			return t, nil
		}
	}
	return ticket.Ticket{}, ports.ErrTicketNotFound
}
func (c *fakeClient) Projects(context.Context) ([]ports.TrackerProject, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	return []ports.TrackerProject{{Key: "ESM", Name: "ESM"}}, nil
}
