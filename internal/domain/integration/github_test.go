package integration

import (
	"errors"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/task"
)

func TestPutRemoveGitHub(t *testing.T) {
	var c Config
	if err := c.PutGitHub(GitHub{ID: "personal"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := c.FindGitHub("personal"); !ok || len(c.GitHub) != 1 || c.Version != Version {
		t.Errorf("%+v", c)
	}
	_ = c.PutGitHub(GitHub{ID: "personal"})
	if len(c.GitHub) != 1 {
		t.Error("put should replace")
	}
	if c.PutGitHub(GitHub{ID: "Bad"}) == nil {
		t.Error("bad id accepted")
	}
	if err := c.RemoveGitHub("personal"); err != nil || len(c.GitHub) != 0 {
		t.Error("remove")
	}
	if err := c.RemoveGitHub("personal"); !errors.Is(err, ErrNotFound) {
		t.Errorf("double remove: %v", err)
	}
}

func TestParseGitHubRemote(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:JuanD0958/grimoire.git":       "JuanD0958/grimoire",
		"git@github.com:JuanD0958/grimoire":           "JuanD0958/grimoire",
		"ssh://git@github.com/JuanD0958/grimoire.git": "JuanD0958/grimoire",
		"https://github.com/JuanD0958/grimoire":       "JuanD0958/grimoire",
		"https://github.com/JuanD0958/grimoire.git":   "JuanD0958/grimoire",
		"https://github.com/JuanD0958/grimoire/":      "JuanD0958/grimoire",
		"https://github.com/acme/web-app.v2.git":      "acme/web-app.v2",
		"https://user@github.com/o/r.git":             "o/r",
		"http://github.com/o/r":                       "o/r",
		"ssh://git@github.com:22/o/r.git":             "o/r",
		"https://GitHub.com/o/r":                      "o/r",
		"git://github.com/o/r.git":                    "o/r",
		"github.com:o/r.git":                          "o/r",
		"git@ssh.github.com:o/r.git":                  "o/r",
		"ssh://git@ssh.github.com:443/o/r.git":        "o/r",
	} {
		if got, ok := ParseGitHubRemote(in); !ok || got != want {
			t.Errorf("%q → %q %v, want %q", in, got, ok, want)
		}
	}
	if got, ok := ParseGitHubRemote(" https://github.com/acme/app\n"); !ok || got != "acme/app" {
		t.Errorf("surrounding whitespace: %q %v", got, ok)
	}
	for _, bad := range []string{
		"", "git@gitlab.com:a/b.git", "https://github.example.com/a/b", "https://evilgithub.com/a/b",
		"https://github.com.evil.com/a/b", "git@github.com.evil.com:a/b.git", "C:/repos/a/b",
		"https://ssh.github.com.evil.com/a/b", "https://github.com/a", "https://github.com/a/b/c", "https://github.com/a/..", "/local/path",
	} {
		if got, ok := ParseGitHubRemote(bad); ok {
			t.Errorf("%q accepted as %q", bad, got)
		}
	}
}

func TestGitHubKeyPrefix(t *testing.T) {
	for in, want := range map[string]string{
		"JuanD0958/grimoire": "GRIMOIRE",
		"acme/web-app.v2":    "WEB_APP_V2",
		"acme/2048-game":     "GH_2048_GAME",
		"acme/_private":      "GH__PRIVATE",
		"my_repo":            "MY_REPO",
		"acme/local":         "GH_LOCAL",
		"acme/Local":         "GH_LOCAL",
		"acme/local-app":     "LOCAL_APP",
	} {
		got := GitHubKeyPrefix(in)
		if got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
		if !task.ValidKey(got + "-1") {
			t.Errorf("%q-1 isn't a valid task key", got)
		}
	}
}
