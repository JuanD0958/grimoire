// Package legacy reads tracker credentials from an older Grimoire config file
// (~/.grimoire/config.yaml with jira_base_url / jira_email / jira_api_token
// and linear_api_token)
// so they can be imported once. The file is never modified.
package legacy

import (
	"errors"
	"os"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// Config is the legacy config file.
type Config struct{ Path string }

var _ ports.LegacyConfig = Config{}

type legacyFile struct {
	JiraBaseURL  string `yaml:"jira_base_url"`
	JiraEmail    string `yaml:"jira_email"`
	JiraAPIToken string `yaml:"jira_api_token"`
	LinearToken  string `yaml:"linear_api_token"`
}

func (c Config) load() (legacyFile, bool) {
	var f legacyFile
	data, err := os.ReadFile(c.Path)
	if err != nil {
		return f, false
	}
	return f, yaml.Unmarshal(data, &f) == nil
}

func (c Config) read() (legacyFile, bool) {
	f, ok := c.load()
	return f, ok && strings.TrimSpace(f.JiraBaseURL) != "" && strings.TrimSpace(f.JiraEmail) != ""
}

// HasLinear implements ports.LegacyConfig.
func (c Config) HasLinear() bool {
	f, ok := c.load()
	return ok && strings.TrimSpace(f.LinearToken) != ""
}

// LinearToken returns the Linear API key for import.
func (c Config) LinearToken() (string, error) {
	f, ok := c.load()
	if !ok || strings.TrimSpace(f.LinearToken) == "" {
		return "", errors.New("no Linear API key in " + c.Path)
	}
	return strings.TrimSpace(f.LinearToken), nil
}

// Jira returns site and email (never the token) when present.
func (c Config) Jira() (ports.LegacyJira, bool) {
	f, ok := c.read()
	if !ok {
		return ports.LegacyJira{}, false
	}
	return ports.LegacyJira{Site: strings.TrimSpace(f.JiraBaseURL), Email: strings.TrimSpace(f.JiraEmail), HasToken: strings.TrimSpace(f.JiraAPIToken) != ""}, true
}

// JiraToken returns the token for import.
func (c Config) JiraToken() (string, error) {
	f, ok := c.read()
	if !ok || strings.TrimSpace(f.JiraAPIToken) == "" {
		return "", errors.New("no Jira token in " + c.Path)
	}
	return strings.TrimSpace(f.JiraAPIToken), nil
}
