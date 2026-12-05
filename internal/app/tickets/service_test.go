package tickets_test

import (
	"context"
	"errors"
	"path/filepath"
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
	svc := tickets.New(home, integ, home, func() time.Time { return now })

	if l := svc.Assigned(ctx, env, false); !errors.Is(l.Err, tickets.ErrNotConfigured) {
		t.Fatalf("unbound: %+v", l)
	}
	if err := svc.Bind(env, "jira:work", []string{" esm "}); err != nil {
		t.Fatal(err)
	}
	if b, _ := svc.Binding(env); b.Projects[0] != "ESM" {
		t.Errorf("binding %+v", b)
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
	if fj.Calls != calls+1 {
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
