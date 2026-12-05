package tui_test

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
)

func TestImportLinearThenBindTeams(t *testing.T) {
	tk := newFakeTickets()
	in := &fakeIntegrations{}
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "+ Add Linear", "Import Linear from old config")
	tm.Type("jjj") // Add Jira → Import Jira → Add Linear → Import Linear
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Import Linear from old config?")
	tm.Type("y")
	waitFor(t, tm, "Teams for esm-api")
	tm.Type(" ")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Saved ticket projects")
	frame := finalFrame(t, tm)
	if tk.source != "linear:personal" || len(tk.bound) != 1 {
		t.Errorf("source=%q bound=%v", tk.source, tk.bound)
	}
	if _, ok := in.cfg.FindLinear("personal"); !ok {
		t.Error("linear integration not saved")
	}
	assertFrame(t, frame, 120, 40)
}

func TestSourcePickerWithTwoIntegrations(t *testing.T) {
	tk := newFakeTickets()
	in := &fakeIntegrations{}
	_ = in.cfg.PutJira(integration.Jira{ID: "work", Site: "https://acme.atlassian.net", Email: "a@b", TokenRef: "secrets:jira/work"})
	_ = in.cfg.PutLinear(integration.Linear{ID: "personal", TokenRef: "secrets:linear/personal"})
	tm := teatest.NewTestModel(t, newModelFull(registered(), newFakeSessions(), tk, in), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-123")
	tm.Type("5")
	waitAll(t, tm, "linear:personal", "Tickets:")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyUp}) // wrap to the last row: Tickets binding
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "Ticket source for esm-api")
	tm.Type("j")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "(linear:personal)")
	_ = finalFrame(t, tm)
}
