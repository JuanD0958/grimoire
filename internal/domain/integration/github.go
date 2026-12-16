package integration

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/JuanD0958/grimoire/internal/domain/task"
)

// FindGitHub returns the GitHub integration with id.
func (c Config) FindGitHub(id string) (GitHub, bool) {
	for _, g := range c.GitHub {
		if g.ID == id {
			return g, true
		}
	}
	return GitHub{}, false
}

// PutGitHub adds or replaces a GitHub integration.
func (c *Config) PutGitHub(g GitHub) error {
	if !ValidID(g.ID) {
		return fmt.Errorf("invalid integration id %q", g.ID)
	}
	if c.Version == 0 {
		c.Version = Version
	}
	for i := range c.GitHub {
		if c.GitHub[i].ID == g.ID {
			c.GitHub[i] = g
			return nil
		}
	}
	c.GitHub = append(c.GitHub, g)
	return nil
}

// RemoveGitHub removes a GitHub integration.
func (c *Config) RemoveGitHub(id string) error {
	for i := range c.GitHub {
		if c.GitHub[i].ID == id {
			c.GitHub = append(c.GitHub[:i], c.GitHub[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("%w: github:%s", ErrNotFound, id)
}

var ghPathPattern = regexp.MustCompile(`^([A-Za-z0-9](?:[A-Za-z0-9-]{0,38}))/([A-Za-z0-9._-]{1,100})$`)

// ParseGitHubRemote extracts "owner/repo" from a github.com remote URL:
// scp-like ([user@]github.com:o/r.git) or a URL (ssh, https, http, git)
// with any user info or port. The host (github.com or ssh.github.com) matches
// case-insensitively; the
// owner/repo case is kept.
func ParseGitHubRemote(remote string) (string, bool) {
	r := strings.TrimSpace(remote)
	var host, path string
	if strings.Contains(r, "://") {
		u, err := url.Parse(r)
		if err != nil {
			return "", false
		}
		host, path = u.Hostname(), u.Path
	} else { // scp-like: [user@]host:path
		hostPart, p, ok := strings.Cut(r, ":")
		if !ok || strings.Contains(hostPart, "/") {
			return "", false
		}
		if i := strings.LastIndex(hostPart, "@"); i >= 0 {
			hostPart = hostPart[i+1:]
		}
		host, path = hostPart, p
	}
	// ssh.github.com is GitHub's ssh-over-443 host, a common ssh_config
	// HostName for github.com.
	if !strings.EqualFold(host, "github.com") && !strings.EqualFold(host, "ssh.github.com") {
		return "", false
	}
	path = strings.TrimPrefix(path, "/")
	path = strings.TrimSuffix(path, "/")
	path = strings.TrimSuffix(path, ".git")
	m := ghPathPattern.FindStringSubmatch(path)
	if m == nil || m[2] == "." || m[2] == ".." {
		return "", false
	}
	return m[1] + "/" + m[2], true
}

// GitHubKeyPrefix turns a repository ("owner/repo" or "repo") into the ticket
// key prefix: the repo name upper-cased, every character outside A-Z, 0-9
// and _ replaced by _, prefixed with GH_ when it doesn't start with a letter
// or would clash with manual task keys (LOCAL).
func GitHubKeyPrefix(repo string) string {
	if i := strings.LastIndex(repo, "/"); i >= 0 {
		repo = repo[i+1:]
	}
	var b strings.Builder
	for _, r := range strings.ToUpper(repo) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	p := b.String()
	if p == "" || p[0] < 'A' || p[0] > 'Z' || p == task.LocalPrefix {
		p = "GH_" + p
	}
	return p
}
