package tui_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui"
)

const longJiraErr = "401 from acme.atlassian.net: the API token was revoked by an administrator and every request is refused until a new one is created"

// withIntegrations has one Jira, one Linear and one GitHub integration.
func withIntegrations() *fakeIntegrations {
	return &fakeIntegrations{cfg: integration.Config{
		Jira:   []integration.Jira{{ID: "work", Site: "https://acme.atlassian.net", Email: "ana@acme.com", TokenRef: "secret-ref-jira"}},
		Linear: []integration.Linear{{ID: "personal", TokenRef: "secret-ref-linear"}},
		GitHub: []integration.GitHub{{ID: "gh"}},
	}}
}

// Settings rows of withIntegrations (the legacy Jira is already imported):
// 0 jira, 1 +Add Jira, 2 linear, 3 +Add Linear, 4 github, 5 +Add GitHub, 6 Tickets.
// Rows of a fresh fakeIntegrations: 0 +Add Jira, 1 Import Jira, 2 +Add Linear,
// 3 Import Linear, 4 +Add GitHub, 5 Tickets.
func openSettings(t *testing.T, in *fakeIntegrations, w, h int, down int, want ...string) *teatest.TestModel {
	t.Helper()
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), newFakeTickets(), in), teatest.WithInitialTermSize(w, h))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	tm.Type(strings.Repeat("j", down))
	waitAll(t, tm, want...)
	return tm
}

func mustContain(t *testing.T, frame string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(frame, w) {
			t.Errorf("frame lacks %q:\n%s", w, frame)
		}
	}
}

func mustNotContain(t *testing.T, frame string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(frame, b) {
			t.Errorf("frame has %q:\n%s", b, frame)
		}
	}
}

// R1.S1, R2.S1, R3.S1, R3.S4: a healthy Jira row.
func TestSettingsPaneJiraHealthy(t *testing.T) {
	tm := openSettings(t, withIntegrations(), 120, 40, 0, "Last check", "just now")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "jira:work", "Type", "Jira", "Endpoint", "acme.atlassian.net", "Account", "Ana", "Keys", "test the connection", "rotate the token", "remove the integration")
	mustNotContain(t, frame, "Select a ticket (1)", "What to do", "⏎ open/test")
}

// R1.S2: the pane follows the selection.
func TestSettingsPaneFollowsSelection(t *testing.T) {
	tm := openSettings(t, withIntegrations(), 120, 40, 0, "rotate the token")
	tm.Type("jjjjjj") // the Tickets row
	waitAll(t, tm, "The source and projects decide which tickets")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "Tickets for esm-api")
	mustNotContain(t, frame, "rotate the token", "Endpoint")
}

// R1.S3: other tabs keep their workspace.
func TestSettingsPaneOtherTabsUnchanged(t *testing.T) {
	tm := openSettings(t, withIntegrations(), 120, 40, 0, "Last check")
	tm.Type("1")
	waitAll(t, tm, "Add retry policy")
	frame := finalFrame(t, tm)
	mustNotContain(t, frame, "Endpoint", "Last check")
}

// R2.S2, R2.S3: the full error wraps in the pane and the remedy follows.
func TestSettingsPaneErrorAndRemedy(t *testing.T) {
	in := withIntegrations()
	in.jiraErr = errors.New(longJiraErr)
	tm := openSettings(t, in, 100, 40, 0, "What to do")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "Last check failed", "refused", "created", "Press r to rotate the token, or t to test again.")
	mustNotContain(t, frame, "Account")
}

func TestSettingsPaneGitHubRemedy(t *testing.T) {
	in := withIntegrations()
	in.ghErr = fmt.Errorf("%w: run `gh auth login`", ports.ErrUnauthorized)
	tm := openSettings(t, in, 120, 40, 4, "What to do")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "github:gh", "GitHub CLI (gh)", "no token is stored", "Fix the problem above", "test the connection", "remove the integration")
	// R3.S2: no rotate on GitHub.
	mustNotContain(t, frame, "rotate the token", "rotate the key")
}

// R2.S4, R3.S1: Linear.
func TestSettingsPaneLinear(t *testing.T) {
	tm := openSettings(t, withIntegrations(), 120, 40, 2, "rotate the key")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "linear:personal", "Linear", "rotate the key", "remove the integration")
}

// R5: Add and Import rows, and R3.S3 (only ⏎).
func TestSettingsPaneActionRows(t *testing.T) {
	cases := []struct {
		down int
		want []string
	}{
		{0, []string{"Add Jira", "id.atlassian.com", "your site", "account email"}},
		{1, []string{"Import Jira from the old config", "acme.atlassian.net", "ana@acme.com", "old file is not"}},
		{2, []string{"Add Linear", "personal API key"}},
		{3, []string{"Import Linear from the old config", "API key from the old config"}},
		{4, []string{"Add GitHub", "connection name", "auth login", "token is"}},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.want[0]), func(t *testing.T) {
			tm := openSettings(t, &fakeIntegrations{}, 120, 40, c.down, c.want[0])
			frame := finalFrame(t, tm)
			mustContain(t, frame, append(c.want, "Keys")...)
			mustNotContain(t, frame, "Last check", "rotate the", "remove the integration", "test the connection", "Select a ticket (1)")
		})
	}
}

// R4.S3: no integration yet.
func TestSettingsPaneBindingNoIntegration(t *testing.T) {
	tm := openSettings(t, &fakeIntegrations{}, 120, 40, 5, "Add an integration first.")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "Tickets for esm-api", "not configured")
	mustNotContain(t, frame, "to choose the source and projects")
}

// R4.S1, R4.S2.
func TestSettingsPaneBinding(t *testing.T) {
	tk := newFakeTickets()
	tk.source, tk.bound = "jira:work", []string{"ESM", "OPS"}
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, withIntegrations()), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	tm.Type(strings.Repeat("j", 6))
	waitAll(t, tm, "to choose the source and projects")
	frame := finalFrame(t, tm)
	mustContain(t, frame, "Tickets for esm-api", "jira:work", "ESM, OPS")
	mustNotContain(t, frame, "Add an integration first.", "not configured")

	tm = openSettings(t, withIntegrations(), 120, 40, 6, "not configured", "to choose the source and projects")
	frame = finalFrame(t, tm)
	mustContain(t, frame, "Tickets for esm-api", "not configured", "to choose the source and projects")
	mustNotContain(t, frame, "Add an integration first.")
}

// R6.S1, R6.S2: no integrations service: the pane is blank.
func TestSettingsPaneNoService(t *testing.T) {
	s := newFakeSessions()
	m := tui.New(tui.Options{Envs: registered(), Onboarding: fakeOnboarding{}, Sessions: s, Tasks: fakeTasks{s}, Tickets: newFakeTickets(),
		Cwd: "/code/esm-api", Version: "v0.1.0", PrefixKey: "ctrl+]", Mouse: true, SelectModifier: "⌥"})
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "esm-api")
	tm.Type("5")
	waitAll(t, tm, "settings.yaml")
	frame := finalFrame(t, tm)
	mustNotContain(t, frame, "Keys", "Endpoint", "Select a ticket (1)")
}

// R6.S3: nothing secret reaches the pane.
func TestSettingsPaneNoSecrets(t *testing.T) {
	for _, down := range []int{0, 1, 2, 4, 6} {
		tm := openSettings(t, withIntegrations(), 120, 40, down, "Keys")
		frame := finalFrame(t, tm)
		mustNotContain(t, frame, "secret-ref")
	}
}

// R3, R6.S4: the keys the pane lists are the keys that act on the row.
func TestSettingsPaneKeysMatchHandlers(t *testing.T) {
	// r opens the rotate form on Jira, and does nothing on GitHub.
	tm := openSettings(t, withIntegrations(), 120, 40, 0, "rotate the token")
	tm.Type("r")
	waitAll(t, tm, "Rotate token · jira:work")
	_ = finalFrame(t, tm)

	tm = openSettings(t, withIntegrations(), 120, 40, 4, "Endpoint")
	tm.Type("r")
	tm.Type("d")
	waitAll(t, tm, "Remove github:gh?")
	frame := finalFrame(t, tm)
	mustNotContain(t, frame, "Rotate token")

	// d does nothing on an Add row.
	tm = openSettings(t, withIntegrations(), 120, 40, 1, "Add Jira")
	tm.Type("d")
	tm.Type("r")
	frame = finalFrame(t, tm)
	mustNotContain(t, frame, "Remove ", "Rotate token")
}

// R3.S1: t on an integration row re-runs the check, as the pane says.
func TestSettingsPaneTestKey(t *testing.T) {
	in := withIntegrations()
	tm := openSettings(t, in, 120, 40, 0, "test the connection")
	before := in.jiraChecks()
	tm.Type("t")
	deadline := time.Now().Add(3 * time.Second)
	for in.jiraChecks() <= before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if in.jiraChecks() <= before {
		t.Errorf("t did not run a check: %d calls", in.jiraChecks())
	}
	_ = finalFrame(t, tm)
}

// R3.S4: the footer is gone.
func TestSettingsListHasNoFooter(t *testing.T) {
	tm := openSettings(t, withIntegrations(), 120, 40, 0, "INTEGRATIONS")
	frame := finalFrame(t, tm)
	mustNotContain(t, frame, "⏎ open/test")
}

// Edge: nothing overflows at any size.
func TestSettingsPaneSizes(t *testing.T) {
	for _, sz := range []struct{ w, h int }{{200, 50}, {100, 30}, {70, 24}} {
		for _, down := range []int{0, 1, 6} {
			in := withIntegrations()
			in.jiraErr = errors.New(longJiraErr)
			tm := openSettings(t, in, sz.w, sz.h, down, "Keys")
			frame := finalFrame(t, tm)
			assertFrame(t, frame, sz.w, sz.h)
			if down == 0 { // a short terminal clips the long error, never the keys
				mustContain(t, frame, "remove the integration")
			}
		}
	}
}

// Goldens: an integration row and an Add row.
func TestSettingsPaneIntegrationGolden(t *testing.T) {
	in := withIntegrations()
	in.jiraErr = errors.New(longJiraErr)
	tm := openSettings(t, in, 100, 30, 0, "What to do")
	golden.RequireEqual(t, []byte(finalFrame(t, tm)))
}

func TestSettingsPaneAddGolden(t *testing.T) {
	tm := openSettings(t, &fakeIntegrations{}, 100, 30, 0, "id.atlassian.com")
	golden.RequireEqual(t, []byte(finalFrame(t, tm)))
}
