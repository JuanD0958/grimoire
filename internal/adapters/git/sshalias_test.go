package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSSHHostAndWithSSHHost(t *testing.T) {
	cases := []struct {
		remote   string
		host     string
		ok       bool
		replaced string // withSSHHost(remote, "github.com"), when ok
	}{
		{"git@gh-work:o/r.git", "gh-work", true, "git@github.com:o/r.git"},
		{"gh-work:o/r.git", "gh-work", true, "github.com:o/r.git"},
		{"ssh://git@gh-work/o/r.git", "gh-work", true, "ssh://git@github.com/o/r.git"},
		{"ssh://git@gh-work:2222/o/r.git", "gh-work", true, "ssh://git@github.com:2222/o/r.git"},
		{"https://github.com/o/r.git", "", false, ""},
		{"/srv/git/repo.git", "", false, ""},
		{"../repo", "", false, ""},
		{"", "", false, ""},
	}
	for _, c := range cases {
		host, ok := sshHost(c.remote)
		if host != c.host || ok != c.ok {
			t.Errorf("sshHost(%q) = %q, %v; want %q, %v", c.remote, host, ok, c.host, c.ok)
			continue
		}
		if ok {
			if got := withSSHHost(c.remote, "github.com"); got != c.replaced {
				t.Errorf("withSSHHost(%q) = %q, want %q", c.remote, got, c.replaced)
			}
		}
	}
}

// stubSSH writes an executable that prints out for `ssh -G` (or exits 1 when
// fail is set) and returns its path.
func stubSSH(t *testing.T, out string, fail bool) string {
	t.Helper()
	script := "#!/bin/sh\nprintf '%s\\n' '" + out + "'\n"
	if fail {
		script = "#!/bin/sh\nexit 1\n"
	}
	p := filepath.Join(t.TempDir(), "ssh")
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func addOrigin(t *testing.T, repo, url string) {
	t.Helper()
	// Keep the user's url.<base>.insteadOf rules out of `git remote get-url`.
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
	old := sshResolveTimeout
	sshResolveTimeout = time.Minute
	t.Cleanup(func() { sshResolveTimeout = old })
	cmd := exec.Command("git", "remote", "add", "origin", url)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
}

func TestRemoteURLResolvesSSHAlias(t *testing.T) {
	repo, _ := newRepo(t)
	addOrigin(t, repo, "git@gh-work:acme/widgets.git")
	ctx := context.Background()

	g := &CLI{SSH: stubSSH(t, "user git\nhostname github.com\nport 22", false)}
	if got, err := g.RemoteURL(ctx, repo, "origin"); err != nil || got != "git@github.com:acme/widgets.git" {
		t.Errorf("alias: %q %v, want the github.com URL", got, err)
	}

	// ssh failing or missing leaves the URL as git reports it.
	for name, ssh := range map[string]string{
		"ssh fails":    stubSSH(t, "", true),
		"ssh missing":  filepath.Join(t.TempDir(), "no-such-ssh"),
		"host echoed":  stubSSH(t, "hostname gh-work", false),
		"no hostname":  stubSSH(t, "user git", false),
		"empty output": stubSSH(t, "", false),
	} {
		g := &CLI{SSH: ssh}
		if got, err := g.RemoteURL(ctx, repo, "origin"); err != nil || got != "git@gh-work:acme/widgets.git" {
			t.Errorf("%s: %q %v, want the URL unchanged", name, got, err)
		}
	}
}

// A `Host github.com` block pointing at ssh.github.com:443 must not rewrite a
// remote that already names GitHub.
func TestRemoteURLKeepsGitHubRemotes(t *testing.T) {
	repo, _ := newRepo(t)
	addOrigin(t, repo, "git@github.com:acme/widgets.git")
	g := &CLI{SSH: stubSSH(t, "hostname ssh.github.com\nport 443", false)}
	got, err := g.RemoteURL(context.Background(), repo, "origin")
	if err != nil || got != "git@github.com:acme/widgets.git" {
		t.Errorf("github.com remote: %q %v, want it unchanged", got, err)
	}
}

func TestRemoteURLSkipsSSHForOtherRemotes(t *testing.T) {
	repo, _ := newRepo(t)
	addOrigin(t, repo, "https://github.com/acme/widgets.git")
	// A stub that would rewrite everything proves ssh isn't consulted.
	g := &CLI{SSH: stubSSH(t, "hostname example.invalid", false)}
	got, err := g.RemoteURL(context.Background(), repo, "origin")
	if err != nil || got != "https://github.com/acme/widgets.git" {
		t.Errorf("https remote: %q %v, want it unchanged", got, err)
	}
}
