package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

// applyTicketFilter opens the filter on the Tickets tab, types q and confirms it.
func applyTicketFilter(t *testing.T, tm *teatest.TestModel, q string) {
	t.Helper()
	tm.Type("/" + q)
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "esc clears")
}

// NAV Esc must clear an applied filter, as the "esc clears" hint promises.
func TestTicketsEscClearsAppliedFilter(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-130")
	applyTicketFilter(t, tm, "pagination")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "esc clears") || !strings.Contains(frame, "Add retry policy") {
		t.Errorf("Esc left the filter applied:\n%s", frame)
	}
}

// A filter with no matches must not claim there are no assigned tickets.
func TestTicketsNoMatchEmptyState(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "ESM-130")
	applyTicketFilter(t, tm, "zzzz")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "No assigned tickets.") || !strings.Contains(frame, "No tickets match 'zzzz'") {
		t.Errorf("wrong empty state for a no-match filter:\n%s", frame)
	}
}

// Without a filter and without tickets, the plain empty text stays.
func TestTicketsNoTicketsEmptyState(t *testing.T) {
	tk := newFakeTickets()
	tk.list.Tickets = nil
	fs := newFakeSessions()
	fs.tasks = nil
	tm := teatest.NewTestModel(t, newModelFull(registered(), fs, tk, &fakeIntegrations{}), teatest.WithInitialTermSize(120, 40))
	waitFor(t, tm, "No assigned tickets.")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "No tickets match") {
		t.Errorf("no-ticket state must not mention a filter:\n%s", frame)
	}
}
