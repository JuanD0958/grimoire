package tui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// jumpTarget is a session or task that needs the user.
type jumpTarget struct {
	id      string // "s:<session id>" or "t:<task key>"
	session string // set for a session needing attention
	task    string // task key
}

// waitingTargets lists what needs the user, in the order the jump key cycles:
// background sessions needing attention (start order), then tasks with open
// evidence requests (ticket list order). A task with both counts once, as its
// session. The attached session is never a target: it is left out unless
// withCurrent is set, which the cursor uses to keep its place in the cycle.
func (m *Model) waitingTargets(withCurrent bool) []jumpTarget {
	var out []jumpTarget
	hasSession := map[string]bool{}
	for _, v := range m.live {
		if v.EnvID != m.env.ID || (v.ID == m.current && !withCurrent) {
			continue
		}
		if v.Activity == session.NeedsAttention && v.State.Live() {
			out = append(out, jumpTarget{id: "s:" + v.ID, session: v.ID, task: v.TaskKey})
			hasSession[v.TaskKey] = true
		}
	}
	seen := map[string]bool{}
	add := func(key string) {
		if seen[key] || hasSession[key] || len(m.waiting[key]) == 0 {
			return
		}
		seen[key] = true
		out = append(out, jumpTarget{id: "t:" + key, task: key})
	}
	for _, t := range m.tick.Tickets {
		add(t.Key)
	}
	for _, t := range m.tasks {
		add(t.Key)
	}
	return out
}

// jumpNext opens the next target after the last one jumped to.
func (m *Model) jumpNext() tea.Cmd {
	if len(m.waitingTargets(false)) == 0 {
		m.setNotice("nothing needs you", false)
		return nil
	}
	// Walk the full cycle (attached session included, so the cursor keeps its
	// place) from the target after the last jump, and take the first one that
	// is not the attached session.
	ts := m.waitingTargets(true)
	start := 0
	for i, t := range ts {
		if t.id == m.jumpLast {
			start = i + 1
			break
		}
	}
	var next jumpTarget
	for i := range ts {
		c := ts[(start+i)%len(ts)]
		if c.session == "" || c.session != m.current {
			next = c
			break
		}
	}
	m.jumpLast = next.id
	if next.session != "" {
		m.attach(next.session)
		m.sidebarTab = 0
		m.mode = modeTERM
		return m.resizeCmd(true)
	}
	return m.openTaskPlan(next.task)
}

// openTaskPlan selects the task's Tickets row and shows its Plan tab.
func (m *Model) openTaskPlan(key string) tea.Cmd {
	idx := m.rowIndexFor(key)
	if idx < 0 && (m.filtering || m.filterApplied != "") {
		m.clearFilter()
		idx = m.rowIndexFor(key)
	}
	if idx < 0 && m.expandGroupOf(key) {
		idx = m.rowIndexFor(key)
	}
	if idx < 0 {
		m.setNotice(theme.Attention+" "+key+" needs you, but its row is not listed", false)
		return nil
	}
	m.taskIdx, m.cursorMoved = idx, true
	m.sidebarTab, m.focus = 0, focusWorkspace
	// The Plan tab follows the attached session, so attach the task's live
	// session (staying in NAV) or detach the current one.
	if id, live := m.liveFor(key); live {
		m.attach(id)
	} else if m.current != "" {
		m.current = ""
		m.frame = sessions.Frame{}
		if m.opts.Sessions != nil {
			m.opts.Sessions.SetVisible("")
		}
		m.setNotice(theme.Attention+" "+key+" needs you · w switches back", false)
	}
	m.mode = modeNAV
	return tea.Batch(m.showTab(tabPlan), m.relayout())
}

// rowIndexFor is the index of key's row in the Tickets list, or -1.
func (m *Model) rowIndexFor(key string) int {
	for i, r := range m.ticketRows() {
		if r.hasTask && r.task.Key == key {
			return i
		}
	}
	return -1
}

// jumpCountLabel is the header element, empty when nothing needs the user.
func (m *Model) jumpCountLabel() string {
	n := len(m.waitingTargets(false))
	if n == 0 {
		return ""
	}
	return theme.Warning.Render(theme.Attention + " " + strconv.Itoa(n))
}

// expandGroupOf expands the collapsed group holding key's task, and reports
// whether it did.
func (m *Model) expandGroupOf(key string) bool {
	for _, r := range m.allTicketRows() {
		if r.hasTask && r.task.Key == key {
			g := groupOf(r)
			if m.groupCollapsed[g] {
				m.groupCollapsed[g] = false
				return true
			}
			return false
		}
	}
	return false
}
