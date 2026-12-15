// Package integration holds native tracker integrations (integrations.yaml)
// and secret references. Secrets themselves never live here (ADR-0012). Pure.
package integration

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Version is the schema version of integrations.yaml.
const Version = 1

// Jira is one Jira Cloud integration.
type Jira struct {
	ID       string `yaml:"id"`
	Site     string `yaml:"site"`  // https://acme.atlassian.net
	Email    string `yaml:"email"` // account email for Basic auth
	TokenRef string `yaml:"token_ref"`
}

// Linear is one Linear workspace, reached with a personal API key.
type Linear struct {
	ID       string `yaml:"id"`
	TokenRef string `yaml:"token_ref"`
}

// GitHub is one GitHub Issues integration. It authenticates through the
// logged-in GitHub CLI, so it holds no token reference.
type GitHub struct {
	ID string `yaml:"id"`
}

// Config is ~/.grimoire/config/integrations.yaml.
type Config struct {
	Version int      `yaml:"version"`
	Jira    []Jira   `yaml:"jira"`
	Linear  []Linear `yaml:"linear"`
	GitHub  []GitHub `yaml:"github"`
}

var (
	// ErrNotFound is returned for an unknown integration id.
	ErrNotFound = errors.New("integration not found")
	// ErrExists is returned when adding a duplicate id.
	ErrExists = errors.New("integration already exists")
)

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidID reports whether id is a valid integration id.
func ValidID(id string) bool { return idPattern.MatchString(id) }

// FindJira returns the Jira integration with id.
func (c Config) FindJira(id string) (Jira, bool) {
	for _, j := range c.Jira {
		if j.ID == id {
			return j, true
		}
	}
	return Jira{}, false
}

// PutJira adds or replaces a Jira integration.
func (c *Config) PutJira(j Jira) error {
	if !ValidID(j.ID) {
		return fmt.Errorf("invalid integration id %q", j.ID)
	}
	if c.Version == 0 {
		c.Version = Version
	}
	for i := range c.Jira {
		if c.Jira[i].ID == j.ID {
			c.Jira[i] = j
			return nil
		}
	}
	c.Jira = append(c.Jira, j)
	return nil
}

// RemoveJira deletes the Jira integration with id.
func (c *Config) RemoveJira(id string) error {
	for i := range c.Jira {
		if c.Jira[i].ID == id {
			c.Jira = append(c.Jira[:i], c.Jira[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("%w: jira:%s", ErrNotFound, id)
}

// NormalizeSite turns "acme.atlassian.net" or "https://acme.atlassian.net/"
// into "https://acme.atlassian.net". Only https is accepted.
func NormalizeSite(site string) (string, error) {
	s := strings.TrimSpace(site)
	s = strings.TrimRight(s, "/")
	if strings.HasPrefix(s, "http://") {
		return "", fmt.Errorf("site must use https: %q", site)
	}
	s = strings.TrimPrefix(s, "https://")
	if s == "" || strings.ContainsAny(s, " /?#@") {
		return "", fmt.Errorf("invalid site %q", site)
	}
	return "https://" + s, nil
}

// SecretRef is a reference to a secret: "secrets:<name>" (secrets.yaml) or
// "env:<VAR>" (environment variable, for CI/scripting).
type SecretRef struct {
	Scheme string // "secrets" | "env"
	Name   string
}

var (
	secretNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9/_.-]{0,63}$`)
	envNamePattern    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// ParseRef parses a secret reference.
func ParseRef(ref string) (SecretRef, error) {
	scheme, name, ok := strings.Cut(ref, ":")
	if !ok {
		return SecretRef{}, fmt.Errorf("invalid secret ref %q (want secrets:<name> or env:<VAR>)", ref)
	}
	switch scheme {
	case "secrets":
		if !secretNamePattern.MatchString(name) {
			return SecretRef{}, fmt.Errorf("invalid secret name %q", name)
		}
	case "env":
		if !envNamePattern.MatchString(name) {
			return SecretRef{}, fmt.Errorf("invalid env var name %q", name)
		}
	default:
		return SecretRef{}, fmt.Errorf("unknown secret scheme %q", scheme)
	}
	return SecretRef{Scheme: scheme, Name: name}, nil
}

func (r SecretRef) String() string { return r.Scheme + ":" + r.Name }

// FindLinear returns the Linear integration with id.
func (c Config) FindLinear(id string) (Linear, bool) {
	for _, l := range c.Linear {
		if l.ID == id {
			return l, true
		}
	}
	return Linear{}, false
}

// PutLinear adds or replaces a Linear integration.
func (c *Config) PutLinear(l Linear) error {
	if !ValidID(l.ID) {
		return fmt.Errorf("invalid integration id %q", l.ID)
	}
	if c.Version == 0 {
		c.Version = Version
	}
	for i := range c.Linear {
		if c.Linear[i].ID == l.ID {
			c.Linear[i] = l
			return nil
		}
	}
	c.Linear = append(c.Linear, l)
	return nil
}

// RemoveLinear removes a Linear integration.
func (c *Config) RemoveLinear(id string) error {
	for i := range c.Linear {
		if c.Linear[i].ID == id {
			c.Linear = append(c.Linear[:i], c.Linear[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("%w: linear:%s", ErrNotFound, id)
}

// LinearTokenRef is the default secrets.yaml reference for a Linear integration.
func LinearTokenRef(id string) string { return "secrets:linear/" + id }

// JiraTokenRef is the default secrets.yaml reference for a Jira integration.
func JiraTokenRef(id string) string { return "secrets:jira/" + id }

// TicketSource is "<kind>:<integration-id>" as used in project.yaml
// (tickets.source) and task.yaml (source).
func TicketSource(kind, id string) string { return kind + ":" + id }

// ParseTicketSource splits "jira:work" into ("jira", "work").
func ParseTicketSource(s string) (kind, id string, ok bool) {
	kind, id, ok = strings.Cut(s, ":")
	return kind, id, ok && kind != "" && id != ""
}
