package tui

import (
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func groupsModel() *Model {
	m := New(Options{})
	m.env, m.hasEnv = environment.Environment{ID: "e"}, true
	m.tick = tickets.List{Tickets: []ticket.Ticket{
		{Key: "T-1", Title: "Open ticket"},
		{Key: "T-2", Title: "Finished but still assigned"},
		{Key: "T-3", Title: "Started ticket"},
	}}
	m.tickLoaded = true
	m.tasks = []task.Task{
		{Key: "T-2", Title: "Finished but still assigned", Status: task.Done},
		{Key: "T-3", Title: "Started ticket", Status: task.Active},
		{Key: "L-1", Title: "Local active", Status: task.Active},
		{Key: "L-2", Title: "Local done", Status: task.Done},
	}
	return m
}

// keysOf lists the row ids, in order.
func keysOf(rows []tickRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, rowID(r))
	}
	return out
}

func wantRows(t *testing.T, m *Model, want ...string) {
	t.Helper()
	got := strings.Join(keysOf(m.ticketRows()), " ")
	if w := strings.Join(want, " "); got != w {
		t.Errorf("rows = %s\nwant   %s", got, w)
	}
}

// R2.S1..S6: the task status wins and decides the group.
func TestGroupOf(t *testing.T) {
	cases := []struct {
		name string
		row  tickRow
		want ticketGroup
	}{
		{"ticket without task", tickRow{kind: rowTicket}, groupOpen},
		{"active", tickRow{hasTask: true, task: task.Task{Status: task.Active}}, groupInProgress},
		{"paused", tickRow{hasTask: true, task: task.Task{Status: task.Paused}}, groupInProgress},
		{"new", tickRow{hasTask: true, task: task.Task{Status: task.New}}, groupOpen},
		{"done", tickRow{hasTask: true, task: task.Task{Status: task.Done}}, groupCompleted},
		{"abandoned", tickRow{hasTask: true, task: task.Task{Status: task.Abandoned}}, groupCompleted},
		{"unknown status", tickRow{hasTask: true, task: task.Task{Status: "weird"}}, groupOpen},
	}
	for _, c := range cases {
		if got := groupOf(c.row); got != c.want {
			t.Errorf("%s: groupOf = %v, want %v", c.name, got, c.want)
		}
	}
}

// R1.S1, R2.S2..S5, R3.S1: three groups, COMPLETED collapsed, one row per task.
func TestTicketRowsGroupsAndDefaults(t *testing.T) {
	m := groupsModel()
	wantRows(t, m, "g:IN PROGRESS", "k:T-3", "k:L-1", "g:OPEN", "k:T-1", "g:COMPLETED", "new")
	rows := m.ticketRows()
	if rows[0].count != 2 || rows[3].count != 1 || rows[5].count != 2 || !rows[5].collapsed {
		t.Errorf("counts/collapse wrong: %+v %+v %+v", rows[0], rows[3], rows[5])
	}
	m.groupCollapsed[groupCompleted] = false
	// Tracker tickets first, then local tasks that are not in the ticket list.
	wantRows(t, m, "g:IN PROGRESS", "k:T-3", "k:L-1", "g:OPEN", "k:T-1", "g:COMPLETED", "k:T-2", "k:L-2", "new")
}

// R1.S2, R1.S3: empty groups keep their header.
func TestTicketRowsEmptyGroups(t *testing.T) {
	m := groupsModel()
	m.tick, m.tasks = tickets.List{}, nil
	wantRows(t, m, "g:IN PROGRESS", "g:OPEN", "g:COMPLETED", "new")
	for _, r := range m.ticketRows()[:3] {
		if r.count != 0 {
			t.Errorf("%s count = %d, want 0", r.group, r.count)
		}
	}
}

// R4.S1, S2, S4: a filter searches collapsed groups too, shows the matching
// groups expanded and leaves the stored collapse state alone.
func TestTicketRowsFilterExpandsMatches(t *testing.T) {
	m := groupsModel()
	m.filterApplied = "local"
	wantRows(t, m, "g:IN PROGRESS", "k:L-1", "g:COMPLETED", "k:L-2", "new")
	rows := m.ticketRows()
	if rows[2].count != 1 || rows[2].collapsed {
		t.Errorf("COMPLETED under a filter: %+v", rows[2])
	}
	if !m.groupCollapsed[groupCompleted] {
		t.Error("the filter changed the stored collapse state")
	}
	m.filterApplied = ""
	wantRows(t, m, "g:IN PROGRESS", "k:T-3", "k:L-1", "g:OPEN", "k:T-1", "g:COMPLETED", "new")
}

// R4.S3: no match, no headers.
func TestTicketRowsFilterNoMatch(t *testing.T) {
	m := groupsModel()
	m.filterApplied = "zzzz"
	wantRows(t, m, "new")
}

// R3.S2..S5, R4.S5: collapse and expand on headers and rows.
func TestSetGroupCollapsed(t *testing.T) {
	m := groupsModel()
	m.placeFirstItem()
	if id := m.cursorID(); id != "k:T-3" {
		t.Fatalf("initial cursor = %q, want the first ticket row k:T-3", id)
	}
	m.setGroupCollapsed(false) // expand from a row: nothing
	if m.cursorID() != "k:T-3" {
		t.Errorf("expand from a row moved the cursor to %q", m.cursorID())
	}
	m.setGroupCollapsed(true) // collapse from a row: group collapses, cursor on its header
	if m.cursorID() != "g:IN PROGRESS" || !m.groupCollapsed[groupInProgress] {
		t.Errorf("collapse from a row: cursor %q, collapsed=%v", m.cursorID(), m.groupCollapsed)
	}
	wantRows(t, m, "g:IN PROGRESS", "g:OPEN", "k:T-1", "g:COMPLETED", "new")
	m.setGroupCollapsed(false)
	wantRows(t, m, "g:IN PROGRESS", "k:T-3", "k:L-1", "g:OPEN", "k:T-1", "g:COMPLETED", "new")

	m.selectGroup(groupCompleted)
	m.setGroupCollapsed(false)
	if m.groupCollapsed[groupCompleted] {
		t.Error("expand on the COMPLETED header did not expand it")
	}

	m.filterApplied = "task" // groups are always expanded while filtering
	m.selectGroup(groupCompleted)
	m.setGroupCollapsed(true)
	if m.groupCollapsed[groupCompleted] {
		t.Error("collapse changed state while a filter is applied")
	}
}

// R3.S6, R3.S7, R3.S8: the cursor follows its row across a refresh, and is
// clamped when its row disappears.
func TestCursorSurvivesRefresh(t *testing.T) {
	m := groupsModel()
	m.groupCollapsed[groupCompleted] = false
	m.cursorMoved = true
	m.selectGroup(groupCompleted)
	m.taskIdx++ // T-2, first COMPLETED row
	id := m.cursorID()
	if id != "k:T-2" {
		t.Fatalf("setup: cursor on %q", id)
	}
	// A refresh moves T-3 to COMPLETED: rows above T-2 change, the cursor follows T-2.
	m.tasks[1].Status = task.Done
	m.placeCursor(id)
	if m.cursorID() != "k:T-2" {
		t.Errorf("cursor = %q after a refresh, want k:T-2", m.cursorID())
	}
	// The selected task disappears: the cursor stays valid.
	m.tasks = m.tasks[:1]
	m.placeCursor(id)
	rows := m.ticketRows()
	if m.taskIdx < 0 || m.taskIdx >= len(rows) {
		t.Errorf("cursor %d outside %d rows", m.taskIdx, len(rows))
	}
}

// Until the user moves, late data keeps the cursor on the first item.
func TestCursorStaysOnFirstItemBeforeUserMoves(t *testing.T) {
	m := groupsModel()
	m.tasks = nil // tasks have not arrived yet
	m.placeCursor("")
	if m.cursorID() != "k:T-1" {
		t.Fatalf("cursor = %q, want k:T-1", m.cursorID())
	}
	m.tasks = groupsModel().tasks
	m.placeCursor("k:T-1")
	if m.cursorID() != "k:T-3" {
		t.Errorf("cursor = %q after the tasks arrived, want the first row k:T-3", m.cursorID())
	}
}

// R5.S1: a collapsed header shows when a hidden task needs the user.
func TestCollapsedHeaderAttention(t *testing.T) {
	m := groupsModel()
	m.waiting = map[string][]workflow.EvidenceRequest{"L-2": {{ID: "E1", Status: "open"}}}
	if h := m.ticketRows()[5]; h.group != groupCompleted || !h.attention {
		t.Errorf("collapsed COMPLETED header lacks attention: %+v", h)
	}
	m.groupCollapsed[groupCompleted] = false
	if h := m.ticketRows()[5]; h.attention {
		t.Errorf("an expanded header must not carry the marker: %+v", h)
	}
}

// R5.S2: the jump expands a collapsed group before selecting the row.
func TestJumpExpandsCollapsedGroup(t *testing.T) {
	m := groupsModel()
	m.waiting = map[string][]workflow.EvidenceRequest{"L-2": {{ID: "E1", Status: "open"}}}
	if m.rowIndexFor("L-2") >= 0 {
		t.Fatal("setup: L-2 should be hidden")
	}
	m.openTaskPlan("L-2")
	idx := m.rowIndexFor("L-2")
	if idx < 0 || m.taskIdx != idx {
		t.Errorf("cursor %d, row index %d: the group was not expanded and selected", m.taskIdx, idx)
	}
	if m.groupCollapsed[groupCompleted] {
		t.Error("COMPLETED still collapsed")
	}
	if strings.Contains(m.notice, "not listed") {
		t.Errorf("notice %q", m.notice)
	}
}

// R5.S3: a filter that hides the target is cleared first, then the group expands.
func TestJumpClearsFilterThenExpands(t *testing.T) {
	m := groupsModel()
	m.filterApplied = "ticket"
	m.openTaskPlan("L-2")
	if m.filterApplied != "" || m.rowIndexFor("L-2") < 0 {
		t.Errorf("filter %q, row %d", m.filterApplied, m.rowIndexFor("L-2"))
	}
}

// F1 (review): when the selected task moves into a collapsed group, as when it
// is finished, the cursor goes to that group's header, not to a neighbour.
func TestCursorFollowsFinishedTaskToItsGroupHeader(t *testing.T) {
	m := groupsModel()
	m.cursorMoved = true
	m.placeFirstItem() // T-3, IN PROGRESS
	id := m.cursorID()
	if id != "k:T-3" {
		t.Fatalf("setup: cursor on %q", id)
	}
	m.tasks[1].Status = task.Done // T-3 is finished; COMPLETED is collapsed
	m.placeCursor(id)
	if m.cursorID() != "g:COMPLETED" {
		t.Errorf("cursor = %q after the task moved to COMPLETED, want g:COMPLETED (rows %v)", m.cursorID(), keysOf(m.ticketRows()))
	}

	// Moving into an expanded group keeps the cursor on the task itself.
	m = groupsModel()
	m.groupCollapsed[groupCompleted] = false
	m.cursorMoved = true
	m.placeFirstItem()
	m.tasks[1].Status = task.Done
	m.placeCursor("k:T-3")
	if m.cursorID() != "k:T-3" {
		t.Errorf("cursor = %q, want k:T-3 in the expanded group", m.cursorID())
	}

	// A task that no longer exists falls back to a valid row.
	m = groupsModel()
	m.cursorMoved = true
	m.placeFirstItem()
	m.tasks = nil
	m.placeCursor("k:T-3")
	if n := len(m.ticketRows()); m.taskIdx < 0 || m.taskIdx >= n {
		t.Errorf("cursor %d outside %d rows", m.taskIdx, n)
	}
}

// F2 (review): whitespace alone is not a filter.
func TestWhitespaceFilterIsNotAFilter(t *testing.T) {
	m := groupsModel()
	m.filterApplied = "   "
	wantRows(t, m, "g:IN PROGRESS", "k:T-3", "k:L-1", "g:OPEN", "k:T-1", "g:COMPLETED", "new")
	if !m.groupCollapsed[groupCompleted] || !m.ticketRows()[5].collapsed {
		t.Error("COMPLETED expanded under a whitespace filter")
	}
	m.placeFirstItem()
	m.setGroupCollapsed(true) // still works: this is not a filter
	if !m.groupCollapsed[groupInProgress] {
		t.Error("collapse ignored under a whitespace filter")
	}
}

// R3.S6: movement visits headers but not the rows of a collapsed group, and wraps.
func TestMoveCursorSkipsCollapsedRowsAndWraps(t *testing.T) {
	m := groupsModel()
	// Rows: g:IN PROGRESS, T-3, L-1, g:OPEN, T-1, g:COMPLETED (collapsed), new.
	var seen []string
	m.taskIdx = 0
	for range 8 {
		seen = append(seen, m.cursorID())
		m.moveCursor(1)
	}
	want := []string{"g:IN PROGRESS", "k:T-3", "k:L-1", "g:OPEN", "k:T-1", "g:COMPLETED", "new", "g:IN PROGRESS"}
	if strings.Join(seen, " ") != strings.Join(want, " ") {
		t.Errorf("walk down = %v\nwant        %v", seen, want)
	}
	m.taskIdx = 0
	m.moveCursor(-1)
	if m.cursorID() != "new" {
		t.Errorf("up from the first row = %q, want new (wrap)", m.cursorID())
	}
	m.moveCursor(-1)
	if m.cursorID() != "g:COMPLETED" {
		t.Errorf("up from new = %q, want g:COMPLETED (hidden rows skipped)", m.cursorID())
	}
}

// Review: finishing the first item without moving the cursor first still
// leaves the cursor on the COMPLETED header, not on an unrelated ticket.
func TestFinishWithoutMovingFollowsTaskToItsGroup(t *testing.T) {
	m := groupsModel()
	m.opts.Tasks = stubTasks{}
	m.placeCursor("") // initial load: cursor on the first item, never moved
	if m.cursorMoved || m.cursorID() != "k:T-3" {
		t.Fatalf("setup: cursor %q moved=%v", m.cursorID(), m.cursorMoved)
	}
	m.openFinish()
	id := m.cursorID()
	m.tasks[1].Status = task.Done // the refresh after the finish
	m.placeCursor(id)
	if m.cursorID() != "g:COMPLETED" {
		t.Errorf("cursor = %q after finishing, want g:COMPLETED", m.cursorID())
	}

	// Enter on a row pins it the same way.
	m = groupsModel()
	m.opts.Tasks = stubTasks{}
	m.placeCursor("")
	m.activateTicketRow()
	if !m.cursorMoved {
		t.Error("Enter on a task row did not pin the cursor")
	}
}
