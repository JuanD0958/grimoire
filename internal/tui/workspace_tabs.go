package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Workspace tab indexes (WorkspaceTabs).
const (
	tabTerminal = iota
	tabPlan
	tabContext
	tabChanges
	tabActivity
)

// activityLimit is how many timeline entries the Activity tab keeps.
const activityLimit = 500

// wsState holds the Context, Changes and Activity tabs of one task.
type wsState struct {
	key       string
	ctx       tasks.Context
	launch    sessions.LaunchInfo
	hasLaunch bool
	ticket    string // rendered ticket.md
	changes   tasks.Changes
	pr        *ports.PullRequest
	prErr     error
	timeline  []sessions.TimelineEntry
	loaded    map[int]bool
	err       map[int]string
	scroll    map[int]int
}

func newWsState(key string) wsState {
	return wsState{key: key, loaded: map[int]bool{}, err: map[int]string{}, scroll: map[int]int{}}
}

type wsMsg struct {
	key      string
	tab      int
	ctx      tasks.Context
	launch   sessions.LaunchInfo
	hasLnch  bool
	ticket   string
	changes  tasks.Changes
	pr       *ports.PullRequest
	prErr    error
	timeline []sessions.TimelineEntry
	err      error
}

// wsTabCmd loads the visible Context/Changes/Activity tab for the task.
func (m *Model) wsTabCmd() tea.Cmd {
	tab := m.workspaceTab
	if tab < tabContext || !m.hasEnv || m.opts.Tasks == nil {
		return nil
	}
	key, ok := m.planTask()
	if !ok {
		return nil
	}
	if m.ws.key != key {
		m.ws = newWsState(key)
	}
	svc, sess, ctx, env := m.opts.Tasks, m.opts.Sessions, m.ctx, m.env
	width := max(m.paneSize.Cols-2, 30)
	switch tab {
	case tabContext:
		return func() tea.Msg {
			c, err := svc.Context(ctx, env, key)
			msg := wsMsg{key: key, tab: tab, ctx: c, err: err}
			if err == nil && sess != nil {
				msg.launch, msg.hasLnch, _ = sess.LastLaunch(ctx, env, c.Task)
			}
			if c.TicketMD != "" {
				msg.ticket = renderMarkdown(c.TicketMD, width)
			}
			return msg
		}
	case tabChanges:
		return func() tea.Msg {
			c, err := svc.Changes(ctx, env, key)
			pr, prErr := svc.PullRequest(ctx, env, key)
			return wsMsg{key: key, tab: tab, changes: c, err: err, pr: pr, prErr: prErr}
		}
	default:
		if sess == nil {
			return nil
		}
		return func() tea.Msg {
			tl, err := sess.Timeline(ctx, env, key, activityLimit)
			return wsMsg{key: key, tab: tab, timeline: tl, err: err}
		}
	}
}

func renderMarkdown(md string, width int) string {
	r, err := glamour.NewTermRenderer(glamour.WithStandardStyle("dark"), glamour.WithWordWrap(width))
	if err != nil {
		return md
	}
	out, err := r.Render(md)
	if err != nil {
		return md
	}
	return strings.Trim(out, "\n")
}

func (m *Model) onWsMsg(msg wsMsg) {
	if msg.key != m.ws.key {
		return
	}
	m.ws.loaded[msg.tab] = true
	m.ws.err[msg.tab] = ""
	if msg.err != nil {
		m.ws.err[msg.tab] = msg.err.Error()
	}
	switch msg.tab {
	case tabContext:
		m.ws.ctx, m.ws.launch, m.ws.hasLaunch, m.ws.ticket = msg.ctx, msg.launch, msg.hasLnch, msg.ticket
	case tabChanges:
		m.ws.changes, m.ws.pr, m.ws.prErr = msg.changes, msg.pr, msg.prErr
	case tabActivity:
		m.ws.timeline = msg.timeline
	}
}

// showTab switches the workspace tab and loads what it needs.
func (m *Model) showTab(tab int) tea.Cmd {
	m.workspaceTab = tab
	if tab != tabTerminal {
		m.focus = focusWorkspace
	}
	switch {
	case tab == tabPlan:
		return m.planTabCmd()
	case tab >= tabContext:
		return m.wsTabCmd()
	}
	return nil
}

// tabIfVisible reloads the visible task tab (the selected task may have changed).
func (m *Model) tabIfVisible() tea.Cmd {
	switch {
	case m.workspaceTab == tabPlan:
		return m.planTabCmd()
	case m.workspaceTab >= tabContext:
		return m.wsTabCmd()
	}
	return nil
}

// onWsKey scrolls the Context/Changes/Activity tabs (workspace focus).
func (m *Model) onWsKey(k string) (tea.Model, tea.Cmd, bool) {
	tab := m.workspaceTab
	s := m.ws.scroll[tab]
	// Activity scrolls up from the newest entry; the others down from the top.
	dir := 1
	if tab == tabActivity {
		dir = -1
	}
	switch k {
	case "j", "down":
		s += dir
	case "k", "up":
		s -= dir
	case "pgdown", "space", "ctrl+d":
		s += 10 * dir
	case "pgup", "ctrl+u":
		s -= 10 * dir
	case "g", "home":
		s = 0
		if tab == tabActivity {
			s = len(m.ws.timeline)
		}
	case "G", "end":
		s = 1 << 30
		if tab == tabActivity {
			s = 0
		}
	case "r":
		return m, m.wsTabCmd(), true
	default:
		return m, nil, false
	}
	m.ws.scroll[tab] = max(s, 0)
	return m, nil, true
}

// scrolled applies a top-down scroll offset (clamped) to lines.
func (m *Model) scrolled(tab int, lines []string, h int) []string {
	maxOff := max(len(lines)-h, 0)
	off := min(m.ws.scroll[tab], maxOff)
	m.ws.scroll[tab] = off
	return fitRows(lines[off:], h)
}

func (m *Model) wsLines(w, h int) []string {
	key, ok := m.planTask()
	tab := m.workspaceTab
	switch {
	case m.opts.Tasks == nil:
		return []string{theme.Dim.Render("Unavailable.")}
	case !ok:
		return strings.Split(place(w, h, theme.Dim.Render("Select a task (Tickets tab) or open a session.")), "\n")
	case m.ws.key != key || !m.ws.loaded[tab]:
		return []string{theme.Dim.Render("Loading " + key + "…")}
	case m.ws.err[tab] != "":
		return wrap(theme.Bad.Render(m.ws.err[tab]), w)
	}
	body := h - 1
	var lines []string
	hint := "j/k scroll · pgdn/pgup · g/G top/bottom · r refresh"
	switch tab {
	case tabContext:
		lines = m.scrolled(tab, m.contextBody(w), body)
	case tabChanges:
		lines = m.scrolled(tab, m.changesBody(w), body)
		hint = "j/k scroll · pgdn/pgup · r refresh · d finish task"
	default:
		lines = m.activityBody(w, body)
		hint = "k/j older/newer · G newest · r refresh"
	}
	return append(lines, theme.Info.Render(hint))
}

func kv(label, value string) string {
	return theme.Dim.Render(fmt.Sprintf("%-12s", label)) + value
}

// kvPath is a label + plain value (a path) hard-wrapped at w with the
// continuation lines aligned under the value.
func kvPath(label, value string, w int) []string {
	return chunked(theme.Dim.Render(fmt.Sprintf("%-12s", label)), value, w, 12, theme.Text)
}

// chunked renders head followed by value split into pieces that fit w;
// continuation lines are indented by indent columns.
func chunked(head, value string, w, indent int, st lipgloss.Style) []string {
	first := max(w-lipgloss.Width(head), 8)
	rest := max(w-indent, 8)
	r := []rune(value)
	var out []string
	n := min(first, len(r))
	out = append(out, head+st.Render(string(r[:n])))
	for r = r[n:]; len(r) > 0; r = r[n:] {
		n = min(rest, len(r))
		out = append(out, strings.Repeat(" ", indent)+st.Render(string(r[:n])))
	}
	return out
}

func (m *Model) contextBody(w int) []string {
	c := m.ws.ctx
	t := c.Task
	var out []string
	out = append(out, theme.Text.Bold(true).Render(t.Key)+" "+theme.Text.Render(t.Title)+theme.Dim.Render(" · "+string(t.Status)))
	out = append(out, kv("Branch", theme.Info.Render(t.Worktree.Branch)+theme.Dim.Render(" from "+t.Worktree.Base)))
	out = append(out, kvPath("Worktree", t.Worktree.Path, w)...)
	out = append(out, kvPath("Task folder", c.TaskDir, w)...)
	if t.Workflow != nil {
		out = append(out, kv("Workflow", t.Workflow.ID))
	}
	out = append(out, wrap(kv("Files", strings.Join(c.Artifacts, ", ")), w)...)
	out = append(out, "", theme.Text.Bold(true).Render("Memory offered to the agent"))
	if len(c.Memory) == 0 {
		out = append(out, theme.Dim.Render("none (.grimoire/memory/ is empty)"))
	}
	for _, p := range c.Memory {
		out = append(out, chunked("  ", p, w, 4, theme.Text)...)
	}
	out = append(out, "", theme.Text.Bold(true).Render("Launch command"))
	if !m.ws.hasLaunch {
		out = append(out, theme.Dim.Render("No session launched yet."))
	} else {
		l := m.ws.launch
		mode := "new session"
		if l.Resume {
			mode = "resumed"
		}
		out = append(out, theme.Dim.Render(l.At.Local().Format("2006-01-02 15:04")+" · "+mode))
		out = append(out, argvLines(l.Argv, w)...)
		out = append(out, chunked(theme.Dim.Render("cwd "), l.Dir, w, 4, theme.Text)...)
		for _, e := range l.Env {
			out = append(out, chunked(theme.Dim.Render("env "), e, w, 4, theme.Text)...)
		}
	}
	if m.ws.ticket != "" {
		out = append(out, "", theme.Dim.Render(strings.Repeat("─", w)))
		out = append(out, strings.Split(m.ws.ticket, "\n")...)
	}
	return out
}

// argvLines shows a command with one flag (and its value) per line; long
// values wrap under the flag.
func argvLines(argv []string, w int) []string {
	if len(argv) == 0 {
		return nil
	}
	out := chunked("", argv[0], w, 2, theme.Info)
	for i := 1; i < len(argv); i++ {
		if strings.HasPrefix(argv[i], "-") && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "-") {
			out = append(out, chunked("  "+theme.Text.Render(argv[i])+" ", argv[i+1], w, 4, theme.Dim)...)
			i++
			continue
		}
		out = append(out, chunked("  ", argv[i], w, 4, theme.Text)...)
	}
	return out
}

func (m *Model) changesBody(w int) []string {
	c := m.ws.changes
	b := c.Branch
	var out []string
	branch := theme.Info.Render(c.Task.Worktree.Branch)
	out = append(out, branch+theme.Dim.Render(" · ")+branchState(b, c.Task.Worktree.Base, c.Base))
	out = append(out, m.prLines(w)...)
	if c.Missing {
		return append(out, "", theme.Dim.Render("The worktree was removed (task finished?). Nothing to show."))
	}
	out = append(out, "")
	if len(c.Files) == 0 {
		out = append(out, theme.Dim.Render("No uncommitted changes."))
	} else {
		out = append(out, theme.Text.Bold(true).Render(fmt.Sprintf("Uncommitted (%d)", len(c.Files))))
		untracked := false
		for _, f := range c.Files {
			out = append(out, "  "+statusStyle(f.Code).Render(f.Code)+" "+truncLeft(f.Path, w-6))
			untracked = untracked || f.Code == "??"
		}
		if untracked {
			out = append(out, theme.Dim.Render("  ?? = untracked: listed here, not in the diff below"))
		}
	}
	out = append(out, "")
	if c.Base == "" {
		out = append(out, theme.Warning.Render("Base "+c.Task.Worktree.Base+" not found; showing uncommitted changes only."))
	} else {
		out = append(out, theme.Text.Bold(true).Render("Diff vs "+c.Base)+theme.Dim.Render(" (merge-base, committed + uncommitted)"))
	}
	if strings.TrimSpace(c.Diff) == "" {
		return append(out, theme.Dim.Render("No differences."))
	}
	for _, l := range strings.Split(strings.TrimRight(c.Diff, "\n"), "\n") {
		out = append(out, diffStyle(l).Render(truncRight(expandTabs(l), w)))
	}
	if c.Truncated > 0 {
		out = append(out, theme.Warning.Render(fmt.Sprintf("… %d more lines (diff truncated)", c.Truncated)))
	}
	return out
}

// branchState summarizes push/merge state; base is the task's configured
// base and resolved the ref git actually compared against ("" = unknown).
func branchState(b ports.BranchState, base, resolved string) string {
	switch {
	case b.Base != "":
		base = b.Base
	case resolved != "":
		base = resolved
	}
	sep := theme.Dim.Render(" · ")
	switch {
	case !b.Exists:
		return theme.Dim.Render("branch deleted")
	case b.Unmerged == 0 && b.Upstream == "":
		return theme.Dim.Render("no commits yet (nothing beyond " + base + ")")
	}
	var state string
	switch {
	case b.Upstream == "":
		state = theme.Warning.Render("never pushed")
	case b.Ahead > 0:
		state = theme.Warning.Render(fmt.Sprintf("%d commit(s) not pushed to %s", b.Ahead, b.Upstream))
	default:
		state = theme.Good.Render("pushed") + theme.Dim.Render(", up to date with "+b.Upstream)
	}
	if b.Unmerged > 0 {
		state += sep + fmt.Sprintf("%d commit(s) not on %s", b.Unmerged, base)
	}
	return state
}

func statusStyle(code string) lipgloss.Style {
	switch {
	case code == "??":
		return theme.Dim
	case strings.ContainsAny(code, "D"):
		return theme.Bad
	case strings.ContainsAny(code, "AU"):
		return theme.Good
	}
	return theme.Warning
}

func diffStyle(l string) lipgloss.Style {
	switch {
	case strings.HasPrefix(l, "diff --git"):
		return theme.Text.Bold(true)
	case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"), strings.HasPrefix(l, "index "):
		return theme.Dim
	case strings.HasPrefix(l, "@@"):
		return theme.Info
	case strings.HasPrefix(l, "+"):
		return theme.Good
	case strings.HasPrefix(l, "-"):
		return theme.Bad
	}
	return theme.Text
}

func expandTabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }

func truncRight(s string, w int) string {
	r := []rune(s)
	if w <= 1 || len(r) <= w {
		return s
	}
	return string(r[:w-1]) + "…"
}

// activityBody renders the timeline bottom-up: the newest entry is last and
// the scroll offset counts entries hidden below.
func (m *Model) activityBody(w, h int) []string {
	tl := m.ws.timeline
	if len(tl) == 0 {
		return []string{theme.Dim.Render("No activity yet.")}
	}
	off := min(m.ws.scroll[tabActivity], max(len(tl)-1, 0))
	m.ws.scroll[tabActivity] = off
	end := len(tl) - off
	start := max(end-h, 0)
	var out []string
	for _, e := range tl[start:end] {
		out = append(out, activityLine(e, e.At.Local(), w))
	}
	if off > 0 {
		out = append(out, theme.Dim.Render(fmt.Sprintf("↓ %d newer (G)", off)))
	}
	return fitRows(out, h)
}

func activityLine(e sessions.TimelineEntry, at time.Time, w int) string {
	ts := theme.Dim.Render(at.Format("01-02 15:04:05"))
	mark := theme.Dim.Render("·")
	kind := theme.Text.Render(e.Kind)
	if e.Grimoire {
		mark = lipgloss.NewStyle().Foreground(theme.Accent).Render(theme.Logo)
		kind = lipgloss.NewStyle().Foreground(theme.Accent).Render(e.Kind)
	} else {
		switch e.Kind {
		case "notification":
			mark, kind = theme.Warning.Render(theme.Attention), theme.Warning.Render(e.Kind)
		case "prompt":
			mark = theme.Good.Render(theme.Working)
		}
	}
	detail := strings.Join(strings.Fields(e.Detail), " ")
	line := ts + " " + mark + " " + kind
	if detail != "" {
		room := w - lipgloss.Width(line) - 1
		line += " " + theme.Dim.Render(truncRight(detail, max(room, 4)))
	}
	return line
}

// prLines is the read-only pull request summary in the Changes tab.
func (m *Model) prLines(w int) []string {
	pr, err := m.ws.pr, m.ws.prErr
	switch {
	case errors.Is(err, tasks.ErrNoCodeHost), errors.Is(err, ports.ErrNoCodeHostRemote):
		return []string{theme.Dim.Render("No GitHub remote · pull request status unavailable")}
	case errors.Is(err, ports.ErrCodeHostCLI):
		return wrap(theme.Warning.Render("Pull request status: "+err.Error()), w)
	case err != nil:
		return wrap(theme.Bad.Render("Pull request status: "+err.Error()), w)
	case pr == nil:
		return []string{theme.Dim.Render("No pull request for this branch yet")}
	}
	state := strings.ToLower(pr.State)
	if pr.Draft && pr.State == "OPEN" {
		state = "draft"
	}
	parts := []string{prStateStyle(pr).Render(state)}
	switch pr.ReviewDecision {
	case "APPROVED":
		parts = append(parts, theme.Good.Render("approved"))
	case "CHANGES_REQUESTED":
		parts = append(parts, theme.Warning.Render("changes requested"))
	case "REVIEW_REQUIRED":
		parts = append(parts, theme.Dim.Render("review required"))
	}
	if pr.UnresolvedThreads > 0 {
		parts = append(parts, theme.Warning.Render(fmt.Sprintf("%d unresolved thread(s)", pr.UnresolvedThreads)))
	}
	sep := theme.Dim.Render(" · ")
	out := []string{theme.Text.Bold(true).Render(fmt.Sprintf("PR #%d", pr.Number)) + " " + truncRight(pr.Title, max(w/2, 10)) + sep + strings.Join(parts, sep)}
	if len(pr.Checks) > 0 {
		count := map[ports.CheckState]int{}
		var failing []string
		for _, ch := range pr.Checks {
			count[ch.State]++
			if ch.State == ports.CheckFail {
				failing = append(failing, ch.Name)
			}
		}
		line := theme.Dim.Render("  checks ") + theme.Good.Render(fmt.Sprintf("✓ %d", count[ports.CheckPass]))
		if n := count[ports.CheckFail]; n > 0 {
			line += "  " + theme.Bad.Render(fmt.Sprintf("✕ %d", n))
		}
		if n := count[ports.CheckPending]; n > 0 {
			line += "  " + theme.Warning.Render(fmt.Sprintf("◌ %d", n))
		}
		if n := count[ports.CheckSkipped]; n > 0 {
			line += "  " + theme.Dim.Render(fmt.Sprintf("– %d", n))
		}
		if len(failing) > 0 {
			line += theme.Dim.Render("  failing: ") + theme.Bad.Render(truncRight(strings.Join(failing, ", "), max(w-30, 10)))
		}
		out = append(out, line)
	}
	out = append(out, "  "+theme.Dim.Render(truncRight(pr.URL, w-2)))
	if pr.UnresolvedThreads > 0 && pr.State == "OPEN" {
		out = append(out, "  "+theme.Info.Render("Run /grimoire:address-feedback to work through the review threads"))
	}
	return out
}

func prStateStyle(pr *ports.PullRequest) lipgloss.Style {
	switch {
	case pr.State == "MERGED":
		return lipgloss.NewStyle().Foreground(theme.Accent)
	case pr.State == "CLOSED":
		return theme.Bad
	case pr.Draft:
		return theme.Dim
	}
	return theme.Good
}
