package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// groupedModel has one active and one done local task, plus the two fake
// tickets (both unstarted): IN PROGRESS (1), OPEN (2), COMPLETED (1).
func groupedModel(t *testing.T) *teatest.TestModel {
	t.Helper()
	fs := newFakeSessions()
	fs.tasks = []task.Task{
		{Key: "LOCAL-1", Title: "First task", Status: task.Active, Worktree: task.Worktree{Branch: "task/local-1-first-task"}},
		{Key: "LOCAL-9", Title: "Shipped feature", Status: task.Done, Worktree: task.Worktree{Branch: "task/local-9-shipped-feature"}},
	}
	tm := teatest.NewTestModel(t, newModelFull(registered(), fs, newFakeTickets(), &fakeIntegrations{}), teatest.WithInitialTermSize(120, 40))
	// Whole rows only: teatest streams changed cells, so a header whose count
	// changes cannot be waited for. Both rows appear once tickets and tasks loaded.
	waitAll(t, tm, "LOCAL-1", "ESM-130")
	return tm
}

func pressKeys(tm *teatest.TestModel, keys ...string) {
	for _, k := range keys {
		switch k {
		case "enter":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
		case "left":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyLeft})
		case "right":
			tm.Send(tea.KeyPressMsg{Code: tea.KeyRight})
		default:
			tm.Type(k)
		}
	}
}

// R1.S1, R3.S1: three headers with counts, COMPLETED collapsed and its rows hidden.
func TestTicketsGroupsDefaultView(t *testing.T) {
	tm := groupedModel(t)
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "LOCAL-9") {
		t.Errorf("a done task shows in the collapsed COMPLETED group:\n%s", frame)
	}
	if !strings.Contains(frame, "LOCAL-1") || !strings.Contains(frame, "ESM-123") {
		t.Errorf("active and open rows missing:\n%s", frame)
	}
}

// groupFrame starts the grouped model, sends the keys in order and returns
// the final frame (teatest streams only changed cells, so intermediate text
// cannot be waited for).
func groupFrame(t *testing.T, keys ...string) string {
	t.Helper()
	tm := groupedModel(t)
	pressKeys(tm, keys...)
	return finalFrame(t, tm)
}

const toCompleted = "jjjj" // LOCAL-1 → OPEN → ESM-123 → ESM-130 → COMPLETED

func keysOf(s string) []string { return strings.Split(s, "") }

// R3.S2, R3.S3, R3.S4: expand with →, collapse with ←, toggle with enter, h/l too.
func TestTicketsGroupKeys(t *testing.T) {
	cases := []struct {
		name     string
		keys     []string
		expanded bool
	}{
		{"right expands", append(keysOf(toCompleted), "right"), true},
		{"l expands", append(keysOf(toCompleted), "l"), true},
		{"enter expands", append(keysOf(toCompleted), "enter"), true},
		{"left after right collapses", append(keysOf(toCompleted), "right", "left"), false},
		{"h after l collapses", append(keysOf(toCompleted), "l", "h"), false},
		{"enter twice collapses", append(keysOf(toCompleted), "enter", "enter"), false},
		{"h on a row collapses its group", append(keysOf(toCompleted), "l", "j", "h"), false},
		{"right on a row does nothing", append(keysOf(toCompleted), "l", "j", "l"), true},
	}
	for _, c := range cases {
		frame := groupFrame(t, c.keys...)
		marker, shown := "▸ COMPLETED (1)", false
		if c.expanded {
			marker, shown = "▾ COMPLETED (1)", true
		}
		if !strings.Contains(frame, marker) || strings.Contains(frame, "LOCAL-9") != shown {
			t.Errorf("%s: want %q and LOCAL-9 shown=%v:\n%s", c.name, marker, shown, frame)
		}
	}
}

// R6.S1: a done task is reachable under COMPLETED and enter reopens it.
func TestTicketsDoneTaskReopens(t *testing.T) {
	tm := groupedModel(t)
	pressKeys(tm, "j", "j", "j", "j", "right", "j")
	pressKeys(tm, "enter")
	waitAll(t, tm, "Start LOCAL-9")
}

// R6.S4: enter on a header opens no dialog.
func TestTicketsEnterOnHeaderOpensNothing(t *testing.T) {
	tm := groupedModel(t)
	pressKeys(tm, "j", "enter") // OPEN header
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Start ") {
		t.Errorf("enter on a header opened a dialog:\n%s", frame)
	}
}

// R6.S5: d on a header with no session attached finishes nothing.
func TestTicketsFinishOnHeader(t *testing.T) {
	tm := groupedModel(t)
	pressKeys(tm, "j", "d")
	waitAll(t, tm, "Select a task to finish")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Finish ") {
		t.Errorf("finish modal opened on a header:\n%s", frame)
	}
}

// R4.S1, R4.S5: the filter finds a task in the collapsed group, and the
// group keys do nothing while it is applied.
func TestTicketsFilterFindsCompleted(t *testing.T) {
	for _, extra := range [][]string{nil, {"left"}} {
		tm := groupedModel(t)
		applyTicketFilter(t, tm, "shipped")
		pressKeys(tm, extra...)
		frame := finalFrame(t, tm)
		if !strings.Contains(frame, "▾ COMPLETED (1)") || !strings.Contains(frame, "LOCAL-9") || strings.Contains(frame, "OPEN (") {
			t.Errorf("filter (keys %v): COMPLETED should show expanded with its match and no other group:\n%s", extra, frame)
		}
	}
}

// R4.S2: clearing the filter restores the stored collapse state.
func TestTicketsFilterClearRestoresState(t *testing.T) {
	tm := groupedModel(t)
	applyTicketFilter(t, tm, "shipped")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "▸ COMPLETED (1)") || !strings.Contains(frame, "▾ OPEN (2)") || strings.Contains(frame, "LOCAL-9") {
		t.Errorf("clearing the filter did not restore the groups:\n%s", frame)
	}
}

// R3.S7: the collapse state survives a refresh.
func TestTicketsGroupStateSurvivesRefresh(t *testing.T) {
	tm := groupedModel(t)
	pressKeys(tm, "j", "j", "j", "j", "right")
	pressKeys(tm, "R")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "▾ COMPLETED (1)") || !strings.Contains(frame, "LOCAL-9") {
		t.Errorf("refresh collapsed COMPLETED:\n%s", frame)
	}
}

// R1.S3: no tickets and no tasks.
func TestTicketsGroupsEmptyState(t *testing.T) {
	tk := newFakeTickets()
	tk.list.Tickets = nil
	fs := newFakeSessions()
	fs.tasks = nil
	tm := teatest.NewTestModel(t, newModelFull(registered(), fs, tk, &fakeIntegrations{}), teatest.WithInitialTermSize(120, 40))
	waitAll(t, tm, "No assigned tickets.", "IN PROGRESS (0)", "OPEN (0)", "COMPLETED (0)")
}

// R4.S3: a filter with no match shows no headers.
func TestTicketsGroupsNoMatchHasNoHeaders(t *testing.T) {
	tm := groupedModel(t)
	applyTicketFilter(t, tm, "zzzz")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "IN PROGRESS") || strings.Contains(frame, "COMPLETED") || !strings.Contains(frame, "No tickets match 'zzzz'") {
		t.Errorf("no-match state wrong:\n%s", frame)
	}
}

// R1.S4: the workspace explains a selected header.
func TestTicketsHeaderDetailHint(t *testing.T) {
	tm := groupedModel(t)
	pressKeys(tm, "j")
	waitAll(t, tm, "expand or collapse this group")
}

// h and l mean nothing outside the Tickets tab.
func TestGroupKeysOnlyOnTicketsTab(t *testing.T) {
	frame := groupFrame(t, "2", "l", "h", "1")
	if !strings.Contains(frame, "▾ IN PROGRESS (1)") || !strings.Contains(frame, "▾ OPEN (2)") || !strings.Contains(frame, "▸ COMPLETED (1)") {
		t.Errorf("h/l on Sessions changed the Tickets groups:\n%s", frame)
	}
}

// R7.S1: the help lists the group keys on the Tickets tab.
func TestTicketsHelpListsGroupKeys(t *testing.T) {
	tm := groupedModel(t)
	pressKeys(tm, "?")
	waitAll(t, tm, "collapse / expand the selected group", "on a group header")
}

// Layout of the groups, COMPLETED expanded (wide) and collapsed (narrow).
func TestTicketsGroupsGolden(t *testing.T) {
	for _, c := range []struct {
		name   string
		w, h   int
		expand bool
		want   string
	}{
		{"expanded-100x30", 100, 30, true, "▾ COMPLETED (1)"},
		{"collapsed-90x22", 90, 22, false, "▸ COMPLETED (1)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs := newFakeSessions()
			fs.tasks = []task.Task{
				{Key: "LOCAL-1", Title: "First task", Status: task.Active, Worktree: task.Worktree{Branch: "task/local-1-first-task"}},
				{Key: "LOCAL-9", Title: "Shipped feature", Status: task.Done, Worktree: task.Worktree{Branch: "task/local-9-shipped-feature"}},
			}
			tm := teatest.NewTestModel(t, newModelFull(registered(), fs, newFakeTickets(), &fakeIntegrations{}), teatest.WithInitialTermSize(c.w, c.h))
			waitAll(t, tm, "LOCAL-1", "ESM-130")
			if c.expand {
				pressKeys(tm, "j", "j", "j", "j", "right", "j")
			}
			frame := finalFrame(t, tm)
			assertFrame(t, frame, c.w, c.h)
			if !strings.Contains(frame, c.want) {
				t.Errorf("frame lacks %q:\n%s", c.want, frame)
			}
			golden.RequireEqual(t, []byte(frame))
		})
	}
}

// R5.S1: a collapsed header carries the attention glyph when a hidden task waits for the user.
func TestTicketsCollapsedHeaderAttention(t *testing.T) {
	fs := newFakeSessions()
	fs.tasks = []task.Task{{Key: "LOCAL-9", Title: "Shipped feature", Status: task.Done, Worktree: task.Worktree{Branch: "task/local-9"}}}
	wf := newFakeWorkflows()
	wf.evidence = map[string][]workflow.EvidenceRequest{"LOCAL-9": {{ID: "E1", Status: "open", Title: "check prod"}}}
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(120, 40))
	waitAll(t, tm, "◆") // shown once the open evidence request has loaded
	if frame := finalFrame(t, tm); !strings.Contains(frame, "▸ COMPLETED (1) ◆") {
		t.Errorf("collapsed COMPLETED header lacks the attention glyph:\n%s", frame)
	}
}
