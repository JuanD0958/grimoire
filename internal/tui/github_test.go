package tui_test

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Settings rows without integrations: Add Jira, Import Jira, Add Linear,
// Import Linear, Add GitHub, Tickets.

func TestAddGitHubBindsOrigin(t *testing.T) {
	tk := newFakeTickets()
	in := &fakeIntegrations{}
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "+ Add GitHub")
	tm.Type("jjjj")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Add GitHub Issues", "Connection name", "not a URL", "will show up in Tickets")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})          // id prefilled: github
	waitFor(t, tm, "Tickets now come from github:github") // bound without the picker
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Repository for") {
		t.Error("picker shown although the origin binds automatically")
	}
	if tk.source != "github:github" || len(tk.bound) != 1 || tk.bound[0] != "JuanD0958/grimoire" {
		t.Errorf("source=%q bound=%v", tk.source, tk.bound)
	}
	if _, ok := in.cfg.FindGitHub("github"); !ok {
		t.Error("github integration not saved")
	}
	assertFrame(t, frame, 120, 40)
}

func TestAddGitHubWithoutGH(t *testing.T) {
	in := &fakeIntegrations{ghErr: fmt.Errorf("%w: gh is not installed (brew install gh)", ports.ErrUnauthorized)}
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), newFakeTickets(), in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "+ Add GitHub")
	tm.Type("jjjj")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Add GitHub Issues")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "brew install gh")
	_ = finalFrame(t, tm)
	if len(in.cfg.GitHub) != 0 {
		t.Error("saved without gh")
	}
}

func TestGitHubNoOrigin(t *testing.T) {
	tk := newFakeTickets()
	tk.noOrigin = true
	in := &fakeIntegrations{}
	_ = in.cfg.PutGitHub(integration.GitHub{ID: "personal"})
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "github:personal", "Tickets:")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyUp}) // wrap to Tickets
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "needs an origin remote on github.com")
	_ = finalFrame(t, tm)
	if tk.source != "" {
		t.Errorf("bound without origin: %q", tk.source)
	}
}

func TestGitHubStatusAndRemove(t *testing.T) {
	in := &fakeIntegrations{ghErr: fmt.Errorf("%w: run `gh auth login`", ports.ErrUnauthorized)}
	_ = in.cfg.PutGitHub(integration.GitHub{ID: "personal"})
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), newFakeTickets(), in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "github:personal", "✕ run `gh auth login`")
	for range 3 { // wrap: Tickets → Add GitHub → github:personal
		tm.Send(tea.KeyPressMsg{Code: tea.KeyUp})
	}
	tm.Type("d")
	waitAll(t, tm, "Remove github:personal?", "gh login is left as it is")
	tm.Type("y")
	waitFor(t, tm, "Removed github:personal")
	_ = finalFrame(t, tm)
	if strings.Join(in.removed, ",") != "github:personal" || len(in.cfg.GitHub) != 0 {
		t.Errorf("removed=%v cfg=%+v", in.removed, in.cfg.GitHub)
	}
}

func TestTicketsTabGitHubErrors(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: run `gh auth login`", ports.ErrUnauthorized), "run `gh auth login`"},
		{fmt.Errorf("%w: gh: error connecting to api.github.com", ports.ErrUnavailable), "Tracker unreachable · R retry"},
	} {
		tk := newFakeTickets()
		tk.list = tickets.List{Source: "github:personal", Projects: []string{"JuanD0958/grimoire"}, Err: c.err}
		tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, &fakeIntegrations{}), teatest.WithInitialTermSize(120, 40))
		waitFor(t, tm, c.want)
		frame := finalFrame(t, tm)
		if strings.Contains(frame, "Jira") {
			t.Errorf("GitHub error mentions Jira:\n%s", frame)
		}
		assertFrame(t, frame, 120, 40)
	}
}

func TestRebindGitHubDropsOldRepo(t *testing.T) {
	tk := newFakeTickets()
	tk.source, tk.bound = "github:personal", []string{"JuanD0958/old-name"}
	in := &fakeIntegrations{}
	_ = in.cfg.PutGitHub(integration.GitHub{ID: "personal"})
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "github:personal", "Tickets:")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyUp}) // wrap to Tickets
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Repository for esm-api")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Saved ticket projects")
	_ = finalFrame(t, tm)
	if strings.Join(tk.bound, ",") != "JuanD0958/grimoire" {
		t.Errorf("bound %v, want only the current origin", tk.bound)
	}
}

func TestAddGitHubWithoutOrigin(t *testing.T) {
	tk := newFakeTickets()
	tk.noOrigin = true
	in := &fakeIntegrations{}
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "+ Add GitHub")
	tm.Type("jjjj")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Add GitHub Issues")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "needs an origin remote on github.com")
	_ = finalFrame(t, tm)
	if _, ok := in.cfg.FindGitHub("github"); !ok || tk.source != "" {
		t.Errorf("integration saved=%v, source=%q (want saved, unbound)", ok, tk.source)
	}
}
