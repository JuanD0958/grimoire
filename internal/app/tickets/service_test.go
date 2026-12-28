package tickets_test

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/filesecrets"
	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/integrations"
	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func TestAssignedCacheStaleAndBinding(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	_, _ = home.Init()
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	envs := environments.New(git.New(), home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)

	fj := &apptest.FakeJira{Token: "tok", Tickets: []ticket.Ticket{
		{Key: "ESM-1", Title: "open"}, {Key: "ESM-2", Title: "done", StatusDone: true},
	}}
	integ := integrations.New(home, filesecrets.New(home.SecretsPath()), fj, nil, nil)
	if _, err := integ.AddJira(ctx, "work", "acme.atlassian.net", "me@x", "tok"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	svc := tickets.New(home, integ, home, git.New(), func() time.Time { return now })

	if l := svc.Assigned(ctx, env, false); !errors.Is(l.Err, tickets.ErrNotConfigured) {
		t.Fatalf("unbound: %+v", l)
	}
	if err := svc.Bind(env, "jira:work", []string{" esm "}); err != nil {
		t.Fatal(err)
	}
	if b, _ := svc.Binding(env); b.Projects[0] != "ESM" {
		t.Errorf("binding %+v", b)
	}
	if ps, err := svc.AvailableProjects(ctx, env, "jira:work"); err != nil || len(ps) != 1 || !ps[0].Selected {
		t.Errorf("bound project not selected: %+v %v", ps, err)
	}
	// A bound project the tracker no longer lists stays offered and selected.
	if err := svc.Bind(env, "jira:work", []string{"ESM", "ZZZ"}); err != nil {
		t.Fatal(err)
	}
	if ps, err := svc.AvailableProjects(ctx, env, "jira:work"); err != nil || len(ps) != 2 || ps[1].Key != "ZZZ" || !ps[1].Selected {
		t.Errorf("unlisted bound project dropped: %+v %v", ps, err)
	}
	if err := svc.Bind(env, "jira:work", []string{"ESM"}); err != nil {
		t.Fatal(err)
	}
	l := svc.Assigned(ctx, env, false)
	if l.Err != nil || len(l.Tickets) != 1 || l.Tickets[0].Key != "ESM-1" {
		t.Fatalf("first: %+v", l)
	}
	calls := fj.Calls
	_ = svc.Assigned(ctx, env, false) // fresh cache: no call
	if fj.Calls != calls {
		t.Error("cache not used")
	}
	_ = svc.Assigned(ctx, env, true) // R forces
	// A refresh runs two queries: the viewer's tickets, then everyone's.
	if fj.Calls != calls+2 {
		t.Error("force didn't refetch")
	}
	fj.Down = true
	now = now.Add(5 * time.Minute)
	l = svc.Assigned(ctx, env, false)
	if !l.Stale || !errors.Is(l.Err, ports.ErrUnavailable) || len(l.Tickets) != 1 {
		t.Errorf("offline: %+v", l)
	}
	fj.Down = false
	fj.Token = "rotated-elsewhere"
	l = svc.Assigned(ctx, env, true)
	if !errors.Is(l.Err, ports.ErrUnauthorized) || !l.Stale {
		t.Errorf("401: %+v", l)
	}
}

func TestGitHubBindingFromOrigin(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	_, _ = home.Init()
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	envs := environments.New(git.New(), home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)

	fj := &apptest.FakeJira{Token: "tok", Tickets: []ticket.Ticket{{Key: "GRIMOIRE-6", Title: "gh issue", Source: ticket.SourceGitHub}}}
	integ := integrations.New(home, filesecrets.New(home.SecretsPath()), fj, nil, nil)
	if _, err := integ.AddGitHub(ctx, "personal"); err != nil {
		t.Fatal(err)
	}
	svc := tickets.New(home, integ, home, git.New(), nil)
	setOrigin := func(url string) {
		t.Helper()
		_ = exec.Command("git", "-C", repo, "remote", "remove", "origin").Run()
		if url == "" {
			return
		}
		if out, err := exec.Command("git", "-C", repo, "remote", "add", "origin", url).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}

	for _, c := range []struct{ url, want string }{
		{"git@github.com:JuanD0958/grimoire.git", "JuanD0958/grimoire"},
		{"https://github.com/JuanD0958/grimoire", "JuanD0958/grimoire"},
		{"https://github.com/JuanD0958/grimoire.git", "JuanD0958/grimoire"},
	} {
		setOrigin(c.url)
		ps, err := svc.AvailableProjects(ctx, env, "github:personal")
		if err != nil || len(ps) != 1 || ps[0].Key != c.want || !ps[0].Selected {
			t.Errorf("%s: %+v %v", c.url, ps, err)
		}
	}
	for _, url := range []string{"", "git@gitlab.com:acme/app.git"} {
		setOrigin(url)
		if _, err := svc.AvailableProjects(ctx, env, "github:personal"); !errors.Is(err, tickets.ErrNoGitHubOrigin) {
			t.Errorf("origin %q: %v", url, err)
		}
	}

	// AutoBind: no origin → error, nothing bound.
	if bound, err := svc.AutoBind(ctx, env, "github:personal"); bound || !errors.Is(err, tickets.ErrNoGitHubOrigin) {
		t.Errorf("auto-bind without origin: %v %v", bound, err)
	}
	setOrigin("git@github.com:JuanD0958/grimoire.git")
	if bound, err := svc.AutoBind(ctx, env, "jira:work"); bound || err != nil {
		t.Errorf("auto-bind of a non-GitHub source: %v %v", bound, err)
	}
	if bound, err := svc.AutoBind(ctx, env, "github:personal"); !bound || err != nil {
		t.Fatalf("auto-bind: %v %v", bound, err)
	}
	if b, _ := svc.Binding(env); b.Source != "github:personal" || len(b.Projects) != 1 || b.Projects[0] != "JuanD0958/grimoire" {
		t.Errorf("auto-bound %+v", b)
	}
	if bound, err := svc.AutoBind(ctx, env, "github:other"); bound || err != nil {
		t.Errorf("auto-bind must not replace an existing source: %v %v", bound, err)
	}
	if err := svc.Bind(env, "github:personal", []string{" JuanD0958/grimoire "}); err != nil {
		t.Fatal(err)
	}
	b, _ := svc.Binding(env)
	if b.Source != "github:personal" || len(b.Projects) != 1 || b.Projects[0] != "JuanD0958/grimoire" {
		t.Errorf("binding keeps case: %+v", b)
	}
	if l := svc.Assigned(ctx, env, true); l.Err != nil || len(l.Tickets) != 1 {
		t.Errorf("assigned %+v", l)
	}
	if tk, err := svc.Get(ctx, env, "GRIMOIRE-6"); err != nil || tk.Title != "gh issue" {
		t.Errorf("get %+v %v", tk, err)
	}
	if len(fj.GetProjects) != 1 || fj.GetProjects[0] != "JuanD0958/grimoire" {
		t.Errorf("Get got projects %v", fj.GetProjects)
	}
}

type failingRemotes struct{}

func (failingRemotes) RemoteURL(context.Context, string, string) (string, error) {
	return "", errors.New("git: not found")
}

func TestGitHubOriginReadFailure(t *testing.T) {
	svc := tickets.New(nil, nil, nil, failingRemotes{}, nil)
	_, err := svc.AvailableProjects(context.Background(), environment.Environment{Path: "/repo"}, "github:personal")
	if err == nil || errors.Is(err, tickets.ErrNoGitHubOrigin) || !strings.Contains(err.Error(), "git: not found") {
		t.Errorf("want the git error, not ErrNoGitHubOrigin: %v", err)
	}
}

// In a large project the "everyone" query is capped; the viewer's own tickets
// must still be listed, and first.
func TestAssignedListsMineFirst(t *testing.T) {
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, _ := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	_, _ = home.Init()
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	envs := environments.New(git.New(), home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, _ := envs.Register(ctx, plan, false)

	fj := &apptest.FakeJira{Token: "tok",
		Tickets: []ticket.Ticket{{Key: "ESM-1"}, {Key: "ESM-2"}}, // capped: lacks ESM-9
		Mine:    []ticket.Ticket{{Key: "ESM-9"}, {Key: "ESM-2"}},
	}
	integ := integrations.New(home, filesecrets.New(home.SecretsPath()), fj, nil, nil)
	if _, err := integ.AddJira(ctx, "work", "acme.atlassian.net", "me@x", "tok"); err != nil {
		t.Fatal(err)
	}
	svc := tickets.New(home, integ, home, git.New(), time.Now)
	if err := svc.Bind(env, "jira:work", []string{"ESM"}); err != nil {
		t.Fatal(err)
	}
	l := svc.Assigned(ctx, env, true)
	var keys []string
	for _, tk := range l.Tickets {
		keys = append(keys, tk.Key)
	}
	if l.Err != nil || strings.Join(keys, ",") != "ESM-9,ESM-2,ESM-1" {
		t.Fatalf("got %v err %v", keys, l.Err)
	}
}
