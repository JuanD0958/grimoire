package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/keys"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Tasks is the subset of the tasks service the TUI uses.
type Tasks interface {
	List(ctx context.Context, env environment.Environment) ([]task.Task, error)
	Preflight(ctx context.Context, env environment.Environment, req tasks.PreflightRequest) tasks.Preflight
	CheckBranch(ctx context.Context, env environment.Environment, req tasks.PreflightRequest) tasks.Check
	StartFromTicket(ctx context.Context, env environment.Environment, t ticket.Ticket, opts tasks.StartOptions) (task.Task, error)
	CreateManual(ctx context.Context, env environment.Environment, title, description string) (task.Task, error)
	Context(ctx context.Context, env environment.Environment, key string) (tasks.Context, error)
	Changes(ctx context.Context, env environment.Environment, key string) (tasks.Changes, error)
	FileView(ctx context.Context, env environment.Environment, key string, f ports.ChangedFile, mode ports.ViewMode) (ports.FileView, error)
	FinishInfo(ctx context.Context, env environment.Environment, key string) (tasks.FinishInfo, error)
	Finish(ctx context.Context, env environment.Environment, key string, o tasks.FinishOptions) (string, error)
	PullRequest(ctx context.Context, env environment.Environment, key string) (*ports.PullRequest, error)
}

// Tickets is the subset of the tickets service the TUI uses.
type Tickets interface {
	Assigned(ctx context.Context, env environment.Environment, force bool) tickets.List
	Get(ctx context.Context, env environment.Environment, key string) (ticket.Ticket, error)
	Binding(env environment.Environment) (tickets.Binding, error)
	Bind(env environment.Environment, source string, projects []string) error
	AvailableProjects(ctx context.Context, env environment.Environment, source string) ([]ports.TrackerProject, error)
	AutoBind(ctx context.Context, env environment.Environment, source string) (bool, error)
}

type rowKind int

const (
	rowTicket rowKind = iota
	rowTask
	rowNew
	rowGroup // a group header (IN PROGRESS, OPEN, COMPLETED)
)

// ticketGroup is one collapsible section of the Tickets tab.
type ticketGroup int

// The groups, in display order.
const (
	groupInProgress ticketGroup = iota
	groupOpen
	groupCompleted
)

var ticketGroups = []ticketGroup{groupInProgress, groupOpen, groupCompleted}

func (g ticketGroup) String() string {
	switch g {
	case groupInProgress:
		return "IN PROGRESS"
	case groupCompleted:
		return "COMPLETED"
	}
	return "OPEN"
}

// groupOf is the group a ticket or task row belongs to. The task status wins
// over the tracker: a ticket with a task is grouped by its task.
func groupOf(r tickRow) ticketGroup {
	if !r.hasTask {
		return groupOpen
	}
	switch r.task.Status {
	case task.Active, task.Paused:
		return groupInProgress
	case task.Done, task.Abandoned:
		return groupCompleted
	}
	return groupOpen
}

type tickRow struct {
	kind    rowKind
	ticket  ticket.Ticket
	task    task.Task // set for rowTask, and for rowTicket when a task exists
	hasTask bool

	// Set for rowGroup only.
	group     ticketGroup
	count     int  // rows in the group (matches while a filter is active)
	collapsed bool // rows are hidden
	attention bool // collapsed, and a hidden task needs the user
}

// allTicketRows lists assigned tickets (filtered), then local tasks that
// aren't in the ticket list (manual or no longer assigned). It is ungrouped.
func (m *Model) allTicketRows() []tickRow {
	byKey := map[string]task.Task{}
	for _, t := range m.tasks {
		byKey[t.Key] = t
	}
	var rows []tickRow
	seen := map[string]bool{}
	for _, t := range m.tick.Tickets {
		if !t.Matches(m.filterText()) {
			continue
		}
		tk, ok := byKey[t.Key]
		rows = append(rows, tickRow{kind: rowTicket, ticket: t, task: tk, hasTask: ok})
		seen[t.Key] = true
	}
	for _, t := range m.tasks {
		if seen[t.Key] {
			continue
		}
		tt := ticket.Ticket{Key: t.Key, Title: t.Title, Source: t.Source}
		if !tt.Matches(m.filterText()) {
			continue
		}
		rows = append(rows, tickRow{kind: rowTask, ticket: tt, task: t, hasTask: true})
	}
	return rows
}

// ticketRows builds the visible rows of the Tickets tab: a header per group,
// the rows of each expanded group, then the "new manual task" action. While a
// filter is typed or applied, groups with matches show expanded (the stored
// collapse state is untouched) and groups without are left out.
func (m *Model) ticketRows() []tickRow {
	buckets := map[ticketGroup][]tickRow{}
	for _, r := range m.allTicketRows() {
		g := groupOf(r)
		buckets[g] = append(buckets[g], r)
	}
	filtering := m.filterActive()
	var rows []tickRow
	for _, g := range ticketGroups {
		b := buckets[g]
		if filtering && len(b) == 0 {
			continue
		}
		collapsed := !filtering && m.groupCollapsed[g]
		h := tickRow{kind: rowGroup, group: g, count: len(b), collapsed: collapsed}
		if collapsed {
			for _, r := range b {
				if r.hasTask && m.needsUser(r.task.Key) {
					h.attention = true
					break
				}
			}
		}
		rows = append(rows, h)
		if !collapsed {
			rows = append(rows, b...)
		}
	}
	return append(rows, tickRow{kind: rowNew})
}

// needsUser reports whether the task has an open evidence request or a live
// session that needs attention (what the row's attention glyph shows).
func (m *Model) needsUser(key string) bool {
	if len(m.waiting[key]) > 0 {
		return true
	}
	for _, v := range m.live {
		if v.EnvID == m.env.ID && v.TaskKey == key && v.Activity == session.NeedsAttention && v.State.Live() {
			return true
		}
	}
	return false
}

// rowID identifies a row across rebuilds of the list.
func rowID(r tickRow) string {
	switch {
	case r.kind == rowGroup:
		return "g:" + r.group.String()
	case r.kind == rowNew:
		return "new"
	case r.hasTask:
		return "k:" + r.task.Key
	}
	return "k:" + r.ticket.Key
}

// cursorID is the identity of the selected row, "" when there is none.
func (m *Model) cursorID() string {
	if r, ok := m.selectedRow(); ok {
		return rowID(r)
	}
	return ""
}

// placeCursor selects the row with the given id. A task row that is no longer
// visible (it moved into a collapsed group, for example after finishing it)
// leaves the cursor on the header of the group it now belongs to; if the row is
// gone altogether the cursor is clamped. Until the user moves the cursor it
// sits on the first ticket or task.
func (m *Model) placeCursor(id string) {
	if !m.cursorMoved {
		m.placeFirstItem()
		return
	}
	for i, r := range m.ticketRows() {
		if id != "" && rowID(r) == id {
			m.taskIdx = i
			return
		}
	}
	if key, ok := strings.CutPrefix(id, "k:"); ok {
		for _, r := range m.allTicketRows() {
			if r.hasTask && r.task.Key == key && m.selectGroup(groupOf(r)) {
				return
			}
		}
	}
	m.clampCursors()
}

// placeFirstItem puts the cursor on the first ticket or task row, or on the
// first row when there is none.
func (m *Model) placeFirstItem() {
	m.taskIdx = 0
	for i, r := range m.ticketRows() {
		if r.kind == rowTicket || r.kind == rowTask {
			m.taskIdx = i
			return
		}
	}
}

// selectGroup moves the cursor to g's header, and reports whether it is listed.
func (m *Model) selectGroup(g ticketGroup) bool {
	for i, r := range m.ticketRows() {
		if r.kind == rowGroup && r.group == g {
			m.taskIdx = i
			return true
		}
	}
	return false
}

// setGroupCollapsed collapses or expands the group of the selected row. It
// does nothing while a filter is active (matching groups are always shown
// expanded), and expanding from an item row does nothing. A collapse leaves
// the cursor on the group's header.
func (m *Model) setGroupCollapsed(collapse bool) {
	row, ok := m.selectedRow()
	if !ok || m.filterActive() {
		return
	}
	var g ticketGroup
	switch row.kind {
	case rowGroup:
		g = row.group
	case rowTicket, rowTask:
		if !collapse {
			return
		}
		g = groupOf(row)
	default:
		return
	}
	m.groupCollapsed[g] = collapse
	m.cursorMoved = true
	m.selectGroup(g)
}

// onTicketsKey handles left/right (and h/l) on the Tickets tab: collapse and
// expand the selected group. onNavKey calls it from its `switch k`, so the
// drift test sees these keys.
func (m *Model) onTicketsKey(k string) (tea.Model, tea.Cmd, bool) {
	if m.keyContext() != keys.Tickets {
		return m, nil, false
	}
	switch k {
	case "left", "h":
		m.setGroupCollapsed(true)
	case "right", "l":
		m.setGroupCollapsed(false)
	default:
		return m, nil, false
	}
	return m, m.scheduleDetail(), true
}

// filterActive reports whether a filter narrows the list. Whitespace alone
// matches everything (ticket.Matches trims it), so it does not count.
func (m *Model) filterActive() bool {
	return strings.TrimSpace(m.filterText()) != ""
}

func (m *Model) filterText() string {
	if m.filtering {
		return m.filter.Value()
	}
	return m.filterApplied
}

func (m *Model) selectedRow() (tickRow, bool) {
	rows := m.ticketRows()
	if m.taskIdx < 0 || m.taskIdx >= len(rows) {
		return tickRow{}, false
	}
	return rows[m.taskIdx], true
}

// ---------------------------------------------------------------- messages

type ticketsMsg struct {
	list tickets.List
	env  string
}

type detailMsg struct {
	key    string
	ticket ticket.Ticket
	err    error
}

type detailTickMsg struct{ seq int }

// branchCheckMsg is the result of validating an edited branch name. seq drops
// results that arrive after the dialog moved on.
type branchCheckMsg struct {
	seq   int
	name  string
	check tasks.Check
}

type preflightMsg struct {
	pf     tasks.Preflight
	ticket ticket.Ticket
	choice workflows.Choice
	err    error // set when the check was cancelled
}

// ---------------------------------------------------------------- commands

func (m *Model) ticketsCmd(force bool) tea.Cmd {
	if m.opts.Tickets == nil || !m.hasEnv {
		return nil
	}
	svc, ctx, env := m.opts.Tickets, m.ctx, m.env
	m.tickLoading = true
	return func() tea.Msg {
		return ticketsMsg{list: svc.Assigned(ctx, env, force), env: env.ID}
	}
}

// scheduleDetail debounces detail fetches while the cursor moves.
func (m *Model) scheduleDetail() tea.Cmd {
	row, ok := m.selectedRow()
	if !ok || row.kind != rowTicket || m.opts.Tickets == nil {
		return nil
	}
	if _, cached := m.details[row.ticket.Key]; cached {
		return nil
	}
	m.detailSeq++
	seq := m.detailSeq
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return detailTickMsg{seq: seq} })
}

func (m *Model) detailCmd(key string) tea.Cmd {
	svc, ctx, env := m.opts.Tickets, m.ctx, m.env
	return func() tea.Msg {
		t, err := svc.Get(ctx, env, key)
		return detailMsg{key: key, ticket: t, err: err}
	}
}

func (m *Model) preflightCmd(t ticket.Ticket) tea.Cmd {
	svc, wf, env := m.opts.Tasks, m.opts.Workflows, m.env
	return m.runBusy("Checking "+t.Key+"…", true, func(ctx context.Context) tea.Msg {
		msg := preflightMsg{pf: svc.Preflight(ctx, env, tasks.PreflightRequest{Key: t.Key, IssueType: t.Type, Title: t.Title, Suggested: t.Branch}), ticket: t}
		if wf != nil {
			msg.choice = wf.Suggest(ctx, env, t.Key, t.Type)
		}
		// Preflight reports problems as failed checks, so a cancelled one
		// would look like a real result: surface the cancellation instead.
		msg.err = ctx.Err()
		return msg
	})
}

// startCmd creates/reuses the task, then resumes its latest session
// (resume=true) or starts a fresh one.
func (m *Model) startCmd(t ticket.Ticket, resume bool) tea.Cmd {
	tasksSvc, sess, wf, env := m.opts.Tasks, m.opts.Sessions, m.opts.Workflows, m.env
	if d, ok := m.details[t.Key]; ok {
		t = d // snapshot with the description
	}
	pick := ""
	if m.pfTicket.Key == t.Key && !m.pfChoice.Locked {
		pick = m.pfChoice.Suggested
	}
	branch := ""
	if m.pfTicket.Key == t.Key && m.pf.Existing == nil {
		branch = m.pf.Branch // the service ignores it when it equals the default
	}
	return m.runBusy("Starting "+t.Key+"…", false, func(ctx context.Context) tea.Msg {
		tk, err := tasksSvc.StartFromTicket(ctx, env, t, tasks.StartOptions{Branch: branch})
		if err != nil {
			return openedMsg{err: err}
		}
		if wf != nil && pick != "" {
			// Before the session starts, so its skills match the workflow.
			if err := wf.Select(ctx, env, tk.Key, pick); err != nil {
				return openedMsg{err: err}
			}
		}
		var id string
		if resume {
			id, err = sess.Open(ctx, env, tk)
		} else {
			id, err = sess.StartNew(ctx, env, tk)
		}
		return openedMsg{id: id, err: err}
	})
}

// branchCheckCmd validates name for the ticket in the dialog (I/O in a Cmd).
func (m *Model) branchCheckCmd(name string) tea.Cmd {
	svc, ctx, env, t, seq := m.opts.Tasks, m.ctx, m.env, m.pfTicket, m.pfSeq
	return func() tea.Msg {
		c := svc.CheckBranch(ctx, env, tasks.PreflightRequest{Key: t.Key, IssueType: t.Type, Title: t.Title, Branch: name, Suggested: t.Branch})
		return branchCheckMsg{seq: seq, name: name, check: c}
	}
}

// createManualCmd creates a manual task and starts its session while the
// new-task modal stays open. A failed CreateManual comes back notCreated, so
// the modal keeps the fields and shows the error. A non-empty wfID (a
// non-default choice) is applied with Select before the session starts; if
// that or StartNew fails the session is not started, the task is kept and the
// modal closes (a retry would create a second task).
func (m *Model) createManualCmd(title, desc, wfID string) tea.Cmd {
	tasksSvc, sess, wf, env := m.opts.Tasks, m.opts.Sessions, m.opts.Workflows, m.env
	return m.runBusy("Creating task…", false, func(ctx context.Context) tea.Msg {
		tk, err := tasksSvc.CreateManual(ctx, env, title, desc)
		if err != nil {
			return openedMsg{err: err, notCreated: true}
		}
		if wfID != "" && wf != nil {
			if err := wf.Select(ctx, env, tk.Key, wfID); err != nil {
				return openedMsg{err: fmt.Errorf("%s created, but selecting workflow %s failed: %w", tk.Key, wfID, err)}
			}
		}
		id, err := sess.StartNew(ctx, env, tk)
		if err != nil {
			err = fmt.Errorf("%s created, but starting its session failed: %w", tk.Key, err)
		}
		return openedMsg{id: id, err: err}
	})
}

// ---------------------------------------------------------------- update

func (m *Model) onTicketsMsg(msg ticketsMsg) tea.Cmd {
	m.tickLoading = false
	if !m.hasEnv || msg.env != m.env.ID {
		return nil
	}
	id := m.cursorID()
	m.tick = msg.list
	m.tickLoaded = true
	m.placeCursor(id)
	switch err := msg.list.Err; {
	case err == nil, errors.Is(err, tickets.ErrNotConfigured), errors.Is(err, ports.ErrUnavailable):
	case errors.Is(err, ports.ErrUnauthorized):
		m.setNotice(shortErr(err)+" (Settings 5)", true)
	default:
		m.setNotice(err.Error(), true)
	}
	return m.scheduleDetail()
}

func (m *Model) onDetailMsg(msg detailMsg) {
	if msg.err == nil {
		m.details[msg.key] = msg.ticket
	} else {
		m.detailErr[msg.key] = msg.err.Error()
	}
}

func (m *Model) onPreflightMsg(msg preflightMsg) tea.Cmd {
	if m.endBusy(msg.err) {
		m.pfKeepPick = ""
		m.setCancelled()
		return nil
	}
	m.pf, m.pfTicket, m.pfChoice = msg.pf, msg.ticket, msg.choice
	// A re-run (r) keeps the workflow the user picked while it is still offered.
	if pick := m.pfKeepPick; pick != "" && !msg.choice.Locked && slices.Contains(msg.choice.Options, pick) {
		m.pfChoice.Suggested = pick
	}
	m.pfKeepPick, m.pfNote = "", ""
	m.pfSeq++
	m.pfEditing, m.pfChecking = false, false
	m.pfDefault, m.pfDefaultCheck = msg.pf.Branch, tasks.Check{}
	if i := branchCheckIdx(msg.pf.Checks); i >= 0 {
		m.pfDefaultCheck = msg.pf.Checks[i]
	}
	if msg.pf.LiveSession != "" {
		m.attach(msg.pf.LiveSession)
		m.mode = modeTERM
		return m.resizeCmd(true)
	}
	m.modal = modalPreflight
	return nil
}

// activateTicketRow handles Enter on the Tickets tab.
func (m *Model) activateTicketRow() tea.Cmd {
	row, ok := m.selectedRow()
	if !ok || m.opts.Tasks == nil {
		return nil
	}
	switch row.kind {
	case rowNew:
		return m.openNewTask()
	case rowGroup:
		if !m.filterActive() {
			m.groupCollapsed[row.group] = !row.collapsed
			m.cursorMoved = true
		}
		return nil
	default:
		// Acting on a row pins the cursor to it: a later refresh (the task
		// starts, or finishes into a collapsed group) follows it by id.
		m.cursorMoved = true
		if row.hasTask {
			if id, live := m.liveFor(row.task.Key); live {
				m.attach(id)
				m.mode = modeTERM
				return m.resizeCmd(true)
			}
		}
		m.pfKeepPick = ""
		return m.preflightCmd(row.ticket)
	}
}

func branchCheckIdx(cs []tasks.Check) int {
	return slices.IndexFunc(cs, func(c tasks.Check) bool { return c.Name == "Branch" })
}

// canEditBranch: only a new task (with a valid project) has a branch to pick.
func (m *Model) canEditBranch() bool {
	return m.pf.Existing == nil && m.pf.Branch != "" && !m.pfChecking
}

func (m *Model) closePreflight() {
	m.modal = modalNone
	m.pfSeq++ // a pending branch check is now stale
	m.pfEditing, m.pfChecking = false, false
	m.pfNote = ""
	m.pfBranch.Blur()
}

// revertBranch puts the default branch (and its check) back.
func (m *Model) revertBranch() {
	m.pf.Branch = m.pfDefault
	m.setBranchCheck(m.pfDefaultCheck)
}

func (m *Model) setBranchCheck(c tasks.Check) {
	if i := branchCheckIdx(m.pf.Checks); i >= 0 {
		m.pf.Checks = slices.Clone(m.pf.Checks)
		m.pf.Checks[i] = c
		return
	}
	m.pf.Checks = append(slices.Clone(m.pf.Checks), c)
}

func (m *Model) onBranchCheckMsg(msg branchCheckMsg) {
	if msg.seq != m.pfSeq || m.modal != modalPreflight {
		return
	}
	m.pfChecking = false
	m.pfNote = "" // a "wait for the branch check" notice is stale now
	m.pf.Branch = msg.name
	m.setBranchCheck(msg.check) // only the Branch line; the workflow pick stays
}

func (m *Model) onPreflightKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.pfEditing {
		return m.onBranchEditKey(msg)
	}
	m.pfNote = "" // a notice lasts until the next key
	switch msg.String() {
	case "esc", "q":
		m.closePreflight()
	case "enter":
		if note := m.pfBlocked(); note != "" {
			m.pfNote = note
			return m, nil
		}
		m.closePreflight()
		return m, m.startCmd(m.pfTicket, true) // Open resumes the latest session if any
	case "n":
		switch note := m.pfBlocked(); {
		case note != "":
			m.pfNote = note
		case !m.pf.HasSessions:
			m.pfNote = "No earlier session: Enter starts the first one"
		default:
			m.closePreflight()
			return m, m.startCmd(m.pfTicket, false)
		}
	case "b":
		switch {
		case m.pf.Existing != nil:
			m.pfNote = "The branch of an existing task can't be changed"
		case m.pf.Branch == "" && !m.pfChecking:
			m.pfNote = "No branch to edit until project.yaml is valid"
		case m.pfChecking:
			m.pfNote = noteWaitBranch
		default:
			m.pfEditing = true
			m.pfBranch.SetValue(m.pf.Branch)
			m.pfBranch.CursorEnd()
			return m, m.pfBranch.Focus()
		}
	case "w":
		c := &m.pfChoice
		switch {
		case c.Locked:
			m.pfNote = "Workflow is locked: a stage already started"
		case len(c.Options) == 0:
			m.pfNote = "No workflow is available"
		case len(c.Options) == 1:
			m.pfNote = "Only one workflow is available"
		default:
			i := slices.Index(c.Options, c.Suggested)
			c.Suggested = c.Options[(i+1)%len(c.Options)]
		}
	case "r":
		switch {
		case m.pfChecking:
			m.pfNote = noteWaitBranch
		case m.pf.OK():
			m.pfNote = "All checks passed"
		default:
			// Close the modal while the checks run: the busy state and Esc
			// cancel then work as when the modal was first opened.
			if c := m.pfChoice; !c.Locked && slices.Contains(c.Options, c.Suggested) {
				m.pfKeepPick = c.Suggested
			}
			t := m.pfTicket
			m.closePreflight()
			return m, m.preflightCmd(t)
		}
	}
	return m, nil
}

const noteWaitBranch = "Wait for the branch check"

// pfBlocked is the reason enter and n cannot start work now, or "".
func (m *Model) pfBlocked() string {
	switch {
	case m.pfChecking:
		return noteWaitBranch
	case !m.pf.OK():
		return "Fix the problems above first"
	}
	return ""
}

// onBranchEditKey: while the field is focused every key belongs to it, except
// esc (back to the default) and enter (validate).
func (m *Model) onBranchEditKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.pfEditing = false
		m.pfBranch.Blur()
		m.revertBranch()
		return m, nil
	case "enter":
		name := strings.TrimSpace(m.pfBranch.Value())
		m.pfEditing = false
		m.pfBranch.Blur()
		if name == "" || name == m.pfDefault {
			m.revertBranch()
			return m, nil
		}
		m.pfSeq++
		m.pfChecking = true
		return m, m.branchCheckCmd(name)
	}
	return m.updateInputs(msg)
}

// clearFilter leaves filter mode, drops any applied filter and resets the cursor.
func (m *Model) clearFilter() {
	m.filtering = false
	m.filterApplied = ""
	m.filter.SetValue("")
	m.filter.Blur()
	m.placeFirstItem()
}

func (m *Model) onFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.clearFilter()
		return m, nil
	case "enter":
		m.filtering = false
		m.filterApplied = m.filter.Value()
		m.filter.Blur()
		return m, m.scheduleDetail()
	case "down", "up":
		m.moveCursor(map[string]int{"down": 1, "up": -1}[msg.String()])
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	m.placeFirstItem()
	return m, cmd
}

// ---------------------------------------------------------------- views

func (m *Model) ticketTabHeader(w int) []string {
	if m.opts.Tickets == nil {
		return nil
	}
	var line string
	l := m.tick
	switch {
	case !m.tickLoaded && m.tickLoading:
		line = theme.Dim.Render("Loading tickets…")
	case errors.Is(l.Err, tickets.ErrNotConfigured):
		line = theme.Warning.Render("No ticket source · Settings (5)")
	case l.Stale:
		line = theme.Warning.Render(fmt.Sprintf("stale · %s · R retry", ago(l.FetchedAt)))
	case l.Err != nil:
		lines := wrap(theme.Bad.Render(shortErr(l.Err)), w)
		if len(lines) > 5 {
			lines = append(lines[:4], theme.Bad.Render("…"))
		}
		return append(lines, "")
	default:
		line = theme.Dim.Render(fmt.Sprintf("%s · %d · %s", strings.Join(l.Projects, ","), len(l.Tickets), ago(l.FetchedAt)))
		if m.tickLoading {
			line += theme.Dim.Render(" · ↻")
		}
	}
	out := []string{line}
	if m.filtering {
		out = append(out, m.filter.View())
	} else if m.filterApplied != "" {
		out = append(out, theme.Info.Render("/ "+m.filterApplied)+theme.Dim.Render("  esc clears"))
	}
	return out
}

// firstLine is s up to its first line break: tool errors (git) often carry
// several lines, which would overflow a modal.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(line)
}

func shortErr(err error) string {
	switch {
	case errors.Is(err, ports.ErrUnauthorized):
		// Trackers without a stored token (GitHub through its CLI) wrap the fix.
		if fix, ok := strings.CutPrefix(err.Error(), ports.ErrUnauthorized.Error()+": "); ok {
			return fix
		}
		return "The token was rejected · rotate it in Settings"
	case errors.Is(err, ports.ErrUnavailable):
		return "Tracker unreachable · R retry"
	}
	return err.Error()
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
}

func (m *Model) ticketList(w int) []string {
	out := m.ticketTabHeader(w)
	rows := m.ticketRows()
	if len(m.allTicketRows()) == 0 && !m.tickLoading && m.tick.Err == nil && m.tickLoaded {
		if m.filterApplied != "" {
			// Quote only as much of the filter as fits the pane.
			q := truncRight(m.filterApplied, max(w-len("No tickets match '' · esc clears"), 4))
			out = append(out, theme.Dim.Render("No tickets match '"+q+"' · esc clears"))
		} else {
			out = append(out, theme.Dim.Render("No assigned tickets."))
		}
	}
	for i, r := range rows {
		sel := i == m.taskIdx
		switch r.kind {
		case rowNew:
			out = append(out, selectRow(sel, theme.Info.Render("+ New manual task")+theme.Dim.Render(" (n)")))
		case rowGroup:
			marker := "▾"
			if r.collapsed {
				marker = "▸"
			}
			line := theme.Text.Bold(true).Render(fmt.Sprintf("%s %s (%d)", marker, r.group, r.count))
			if r.attention {
				line += " " + theme.Warning.Render(theme.Attention)
			}
			out = append(out, selectRow(sel, line))
		default:
			glyph := " "
			if r.hasTask {
				glyph = theme.Dim.Render("◇")
				if r.task.Status == task.Done {
					glyph = theme.Good.Render("✓")
				}
				if id, ok := m.liveFor(r.task.Key); ok {
					glyph = m.glyphFor(id)
				}
				if len(m.waiting[r.task.Key]) > 0 {
					glyph = theme.Warning.Render(theme.Attention)
				}
			}
			title := r.ticket.Title
			if title == "" {
				title = theme.Dim.Render("untitled")
			}
			out = append(out, selectRow(sel, glyph+" "+theme.Text.Bold(true).Render(r.ticket.Key)+" "+title))
			var meta []string
			if r.kind == rowTicket {
				meta = append(meta, r.ticket.Status)
				if r.ticket.Priority != "" {
					meta = append(meta, priorityStyle(r.ticket.Priority).Render(r.ticket.Priority))
				}
				meta = append(meta, r.ticket.Components...)
			} else {
				meta = append(meta, "local task", r.task.Worktree.Branch)
				if r.task.Status == task.Done {
					meta = append(meta, "done")
				}
			}
			out = append(out, "    "+theme.Dim.Render(strings.Join(meta, " · ")))
			if open := m.waiting[r.task.Key]; len(open) > 0 {
				out = append(out, "    "+theme.Warning.Render(fmt.Sprintf("waiting for you: %s %s", open[0].ID, open[0].Title)))
			}
		}
	}
	return out
}

func priorityStyle(p string) lipgloss.Style {
	switch strings.ToLower(p) {
	case "highest", "high", "critical", "blocker", "urgent":
		return theme.Warning
	}
	return theme.Dim
}

// ticketDetail renders the selected ticket in the workspace (no session).
func (m *Model) ticketDetail(w, h int) []string {
	row, ok := m.selectedRow()
	if ok && row.kind == rowGroup {
		return strings.Split(place(w, h, theme.Dim.Render("⏎ or ←/→ expand or collapse this group.")), "\n")
	}
	if !ok || row.kind == rowNew {
		return strings.Split(place(w, h, theme.Dim.Render("Select a ticket and press ⏎ to start work,\nor n for a manual task.")), "\n")
	}
	t := row.ticket
	if d, ok := m.details[t.Key]; ok {
		t = d
	}
	var lines []string
	lines = append(lines, wrap(theme.Text.Bold(true).Render(t.Key)+"  "+theme.Text.Render(t.Title), w)...)
	var meta []string
	for _, v := range []string{t.Type, t.Status, t.Priority, strings.Join(t.Components, ", ")} {
		if v != "" {
			meta = append(meta, v)
		}
	}
	if len(meta) > 0 {
		lines = append(lines, theme.Dim.Render(strings.Join(meta, " · ")))
	}
	if t.URL != "" {
		lines = append(lines, theme.Info.Render(t.URL))
	}
	if row.hasTask {
		lines = append(lines, theme.Dim.Render("task "+theme.Branch+" "+row.task.Worktree.Branch))
	}
	lines = append(lines, "")
	switch {
	case row.kind == rowTask:
		lines = append(lines, theme.Dim.Render("Local task. ⏎ opens its session."))
	case m.detailErr[t.Key] != "":
		lines = append(lines, theme.Bad.Render(m.detailErr[t.Key]))
	case t.Description == "" && !m.hasDetail(t.Key):
		lines = append(lines, theme.Dim.Render("Loading description…"))
	default:
		for _, l := range strings.Split(strings.TrimSpace(t.Description), "\n") {
			lines = append(lines, wrap(theme.Text.Render(l), w)...)
		}
	}
	hint := "⏎ start work"
	if row.hasTask {
		hint = "⏎ open / resume"
	}
	lines = fitRows(lines, h-1)
	return append(lines, theme.Info.Render(hint))
}

func (m *Model) hasDetail(key string) bool {
	_, ok := m.details[key]
	return ok
}

// pfModalWidth is the width of the Start dialog; pfModalChrome is what its
// border and padding take from the text lines inside it.
func (m *Model) pfModalWidth() int { return min(78, m.w-4) }

const pfModalChrome = 6

func (m *Model) preflightView() string {
	pf := m.pf
	var b strings.Builder
	b.WriteString(theme.Title.Render("Start "+pf.Key) + "  " + theme.Text.Render(m.pfTicket.Title) + "\n\n")
	for _, c := range pf.Checks {
		if c.OK {
			b.WriteString(theme.Good.Render("✓ ") + fmt.Sprintf("%-13s", c.Name) + theme.Dim.Render(c.Detail) + "\n")
		} else {
			b.WriteString(theme.Bad.Render("✕ ") + fmt.Sprintf("%-13s", c.Name) + theme.Bad.Render(c.Detail) + "\n")
			b.WriteString(theme.Dim.Render("  "+c.Fix) + "\n")
		}
	}
	if c := m.pfChoice; c.Suggested != "" {
		line := theme.Good.Render("✓ ") + fmt.Sprintf("%-13s", "Workflow")
		switch {
		case c.Locked:
			line += theme.Text.Render(c.Suggested) + theme.Dim.Render(" · locked: a stage already started")
		case len(c.Options) > 1:
			pos := slices.Index(c.Options, c.Suggested) + 1 // 0 when not an option
			count := ""
			if pos > 0 {
				count = fmt.Sprintf(" %d/%d", pos, len(c.Options))
			}
			head := theme.Dim.Render("‹ ") + theme.Text.Render(c.Suggested) + theme.Dim.Render(" ›"+count)
			tail := theme.KeyHint.Render("w") + theme.Dim.Render(" change")
			if t := m.pfTicket.Type; t != "" {
				tail = theme.Dim.Render("from type "+t+" · ") + tail
			}
			// A long workflow id would wrap mid-hint: move the hints to their own line.
			if lipgloss.Width(line+head+" · "+tail) > m.pfModalWidth()-pfModalChrome {
				line += head + "\n" + strings.Repeat(" ", 15) + tail
			} else {
				line += head + theme.Dim.Render(" · ") + tail
			}
		default:
			line += theme.Text.Render(c.Suggested)
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	if m.pfNote != "" {
		b.WriteString(theme.Warning.Render(m.pfNote) + "\n\n")
	}
	editHint := ""
	if m.canEditBranch() {
		editHint = theme.KeyHint.Render("b") + theme.Dim.Render(" edit branch · ")
	}
	switch {
	case m.pfEditing:
		b.WriteString(m.pfBranch.View() + "\n\n")
		b.WriteString(theme.KeyHint.Render("⏎") + theme.Dim.Render(" check name · ") +
			theme.KeyHint.Render("esc") + theme.Dim.Render(" use the default"))
	case m.pfChecking:
		b.WriteString(theme.Dim.Render("Checking the branch name… · esc cancel"))
	case !pf.OK():
		b.WriteString(editHint + theme.Dim.Render("Fix the problems above · ") + theme.KeyHint.Render("r") + theme.Dim.Render(" re-run checks · esc close"))
	case pf.HasSessions:
		b.WriteString(theme.KeyHint.Render("⏎") + theme.Dim.Render(" resume last session · ") +
			theme.KeyHint.Render("n") + theme.Dim.Render(" new session · esc cancel"))
	default:
		b.WriteString(theme.KeyHint.Render("⏎") + theme.Dim.Render(" create worktree + start session · ") + editHint + theme.Dim.Render("esc cancel"))
	}
	return theme.Modal().Width(m.pfModalWidth()).Render(b.String())
}
