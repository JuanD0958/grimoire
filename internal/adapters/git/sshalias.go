package git

import (
	"context"
	"net"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
)

// sshResolveTimeout bounds one `ssh -G`; a variable so tests on a loaded
// machine can raise it.
var sshResolveTimeout = 3 * time.Second

// resolveSSHAlias replaces the host of an ssh remote with the real host that
// ~/.ssh/config maps it to (`ssh -G` reports it as "hostname"), so
// git@github.com-work:o/r.git reads as git@github.com:o/r.git. Best effort:
// non-ssh remotes, a missing ssh binary or an unknown host return the URL
// unchanged.
func (g *CLI) resolveSSHAlias(ctx context.Context, remote string) string {
	// A remote that already names GitHub is left alone: a `Host github.com`
	// block mapping it to ssh.github.com:443 must not change what git reports.
	if _, known := integration.ParseGitHubRemote(remote); known {
		return remote
	}
	host, ok := sshHost(remote)
	if !ok || strings.HasPrefix(host, "-") {
		return remote
	}
	bin := g.SSH
	if bin == "" {
		bin = "ssh"
	}
	ctx, cancel := context.WithTimeout(ctx, sshResolveTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-G", "--", host).Output()
	if err != nil {
		return remote
	}
	for _, line := range strings.Split(string(out), "\n") {
		real, found := strings.CutPrefix(strings.TrimSpace(line), "hostname ")
		real = strings.TrimSpace(real)
		if found && real != "" && !strings.EqualFold(real, host) {
			return withSSHHost(remote, real)
		}
	}
	return remote
}

// sshHost returns the host of an ssh remote: scp-like ([user@]host:path) or
// ssh://. It reports false for https, local paths and anything else.
func sshHost(remote string) (string, bool) {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil || u.Scheme != "ssh" || u.Hostname() == "" {
			return "", false
		}
		return u.Hostname(), true
	}
	hostPart, _, ok := strings.Cut(remote, ":")
	if !ok || strings.Contains(hostPart, "/") {
		return "", false
	}
	if i := strings.LastIndex(hostPart, "@"); i >= 0 {
		hostPart = hostPart[i+1:]
	}
	return hostPart, hostPart != ""
}

// withSSHHost swaps the host of a remote sshHost accepted, keeping the user,
// port and path.
func withSSHHost(remote, host string) string {
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return remote
		}
		if port := u.Port(); port != "" {
			u.Host = net.JoinHostPort(host, port)
		} else {
			u.Host = host
		}
		return u.String()
	}
	hostPart, path, _ := strings.Cut(remote, ":")
	user := ""
	if i := strings.LastIndex(hostPart, "@"); i >= 0 {
		user = hostPart[:i+1]
	}
	return user + host + ":" + path
}
