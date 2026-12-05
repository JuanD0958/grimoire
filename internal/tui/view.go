package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/tui/keys"
	"github.com/JuanD0958/grimoire/internal/tui/layout"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

const termChromeRows = 3 // context header, tabs, divider above the PTY

func (m *Model) narrow() bool {
	return layout.Compute(m.w, m.h, false).Mode == layout.Drawer
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	if c := m.cursor(); c != nil {
		v.Cursor = c
	}
	return v
}

// cursor places the real cursor over the PTY cursor in TERM mode.
func (m *Model) cursor() *tea.Cursor {
	if m.mode != modeTERM || m.modal != modalNone || m.screen != screenMain || m.workspaceTab != 0 {
		return nil
	}
	v, ok := m.currentView()
	if !ok || !v.State.Live() || !m.frame.Cursor.Visible {
		return nil
	}
	l := m.layout()
	if l.Mode == layout.TooSmall || l.WorkspaceWidth == 0 {
		return nil
	}
	x := l.SidebarWidth + 1 + m.frame.Cursor.X
	y := 1 + 1 + termChromeRows + m.frame.Cursor.Y // header + border + chrome
	if m.frame.Cursor.X >= m.paneSize.Cols || m.frame.Cursor.Y >= m.paneSize.Rows {
		return nil
	}
	return tea.NewCursor(x, y)
}

// render returns the full w×h frame as a string (also used by golden tests).
func (m *Model) render() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	l := m.layout()
	if l.Mode == layout.TooSmall {
		return m.tooSmall()
	}
	var body string
	switch m.screen {
	case screenLoading:
		body = place(m.w, l.BodyHeight, theme.Dim.Render("Loading…"))
	case screenOnboarding:
		body = place(m.w, l.BodyHeight, m.onboardingView())
	default:
		body = m.mainBody(l)
	}
	frame := lipgloss.JoinVertical(lipgloss.Left, m.header(l), body, m.statusBar())
	if box := m.modalView(); box != "" {
		frame = overlay(frame, box, m.w, m.h)
	}
	return frame
}

func (m *Model) tooSmall() string {
	msg := theme.Warning.Render("Terminal too small") + "\n" +
		theme.Dim.Render(fmt.Sprintf("%d×%d · need at least %d×%d", m.w, m.h, layout.MinWidth, layout.MinHeight))
	if n := len(m.runningLive()); n > 0 {
		msg += "\n" + theme.Dim.Render(fmt.Sprintf("%d session(s) still running", n))
	}
	return place(m.w, m.h, msg)
}

// ---------------------------------------------------------------- chrome

func (m *Model) header(l layout.Layout) string {
	left := theme.Title.Render(theme.Logo + " GRIMOIRE")
	if l.ShowSubtitle {
		left += theme.Dim.Render(" · AI Development Command Center")
	}
	envPart := theme.Dim.Render("no environment")
	if m.hasEnv {
		envPart = theme.Text.Render(m.env.ID)
		branch := m.branch
		if v, ok := m.currentView(); ok && v.Branch != "" {
			branch = v.Branch // branch of the focused session
		}
		if branch != "" {
			envPart += theme.Dim.Render(" "+theme.Branch+" ") + theme.Info.Render(branch)
		}
	}
	right := envPart + theme.Dim.Render(" · "+m.opts.Version+" ") + m.healthDot()
	return spread(" "+left, right+" ", m.w)
}

func (m *Model) healthDot() string {
	if !m.toolsDone {
		return theme.Dim.Render(theme.Health)
	}
	for _, t := range m.tools {
		if !t.OK() {
			return theme.Warning.Render(theme.Health)
		}
	}
	return theme.Good.Render(theme.Health)
}

func (m *Model) statusBar() string {
	var left string
	switch {
	case m.screen == screenOnboarding:
		left = theme.ModeNAV.Render("NAV") + " " + theme.Dim.Render("first run · ctrl+c quit")
	case m.mode == modeTERM:
		hint := m.opts.PrefixKey + " esc → NAV · " + m.opts.PrefixKey + " n/p switch · " + m.opts.PrefixKey + " z zoom"
		if m.prefix {
			hint = theme.Warning.Render(m.opts.PrefixKey + " …  esc NAV · n/p session · 1-9 jump · z zoom · P/C/D/A tabs")
		} else if v, ok := m.currentView(); ok && !v.State.Live() {
			hint = "session ended · ⏎ resume · " + m.opts.PrefixKey + " esc → NAV"
		}
		left = theme.ModeTERM.Render("TERM") + " " + theme.Dim.Render(hint)
	default:
		left = theme.ModeNAV.Render("NAV") + " " + theme.Dim.Render(keys.StatusHints)
	}
	right := ""
	switch {
	case m.busy != "":
		right = theme.Info.Render(m.busy) + " "
	case m.notice != "":
		st := theme.Info
		if m.noticeErr {
			st = theme.Bad
		}
		right = st.Render(m.notice) + " "
	}
	if lipgloss.Width(left)+lipgloss.Width(right) > m.w {
		left = ansi.Truncate(left, max(m.w-lipgloss.Width(right)-1, 0), "…")
	}
	return spread(left, right, m.w)
}

// ---------------------------------------------------------------- main body

func (m *Model) mainBody(l layout.Layout) string {
	var parts []string
	if l.SidebarWidth > 0 {
		parts = append(parts, m.sidebar(l.SidebarWidth, l.BodyHeight))
	}
	if l.WorkspaceWidth > 0 {
		parts = append(parts, m.workspace(l.WorkspaceWidth, l.BodyHeight))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

func (m *Model) sidebar(w, h int) string {
	iw, ih := w-2, h-2
	var lines []string
	lines = append(lines, tabRows(SidebarTabs, m.sidebarTab, iw)...)
	lines = append(lines, theme.Dim.Render(strings.Repeat("─", iw)))

	mini := m.miniSessions(iw)
	listRows := ih - len(lines) - len(mini)
	lines = append(lines, fitRows(m.tabList(iw), listRows)...)
	lines = append(lines, mini...)
	return theme.Pane(m.focus == focusSidebar && m.mode == modeNAV).Render(box(lines, iw, ih))
}

func (m *Model) tabList(w int) []string {
	switch m.sidebarTab {
	case 0:
		return m.taskList(w)
	case 1:
		return m.sessionList(w)
	case 2:
		return wrap(theme.Dim.Render("Workflows arrive in M4."), w)
	case 3:
		return wrap(theme.Dim.Render("Plugin recommendations arrive in M7."), w)
	default:
		return wrap(theme.Dim.Render("Settings: edit ~/.grimoire/config/settings.yaml for now."), w)
	}
}

func (m *Model) taskList(w int) []string {
	var out []string
	if len(m.tasks) == 0 {
		out = append(out, wrap(theme.Dim.Render("No tasks yet. Jira tickets arrive in M3."), w)...)
		out = append(out, "")
	}
	for i, t := range m.tasks {
		sel := i == m.taskIdx
		title := t.Title
		if title == "" {
			title = theme.Dim.Render("untitled")
		}
		out = append(out, selectRow(sel, theme.Text.Bold(true).Render(t.Key)+" "+title))
		meta := t.Worktree.Branch
		if id, ok := m.liveFor(t.Key); ok {
			meta = m.glyphFor(id) + " " + meta
		}
		out = append(out, "  "+theme.Dim.Render(meta))
	}
	out = append(out, selectRow(m.taskIdx == len(m.tasks), theme.Info.Render("+ New scratch task")+theme.Dim.Render(" (n)")))
	return out
}

func (m *Model) sessionList(w int) []string {
	live := m.envLive()
	if len(live)+len(m.history) == 0 {
		return wrap(theme.Dim.Render("No sessions yet. Start one from the Tickets tab."), w)
	}
	var out []string
	i := 0
	for _, v := range live {
		out = append(out, selectRow(i == m.sessIdx, m.sessionLine(v)))
		i++
	}
	if len(m.history) > 0 {
		out = append(out, theme.Dim.Render("previous"))
	}
	for _, v := range m.history {
		out = append(out, selectRow(i == m.sessIdx, m.sessionLine(v)))
		i++
	}
	return out
}

func (m *Model) sessionLine(v sessions.View) string {
	unseen := " "
	if v.Unseen {
		unseen = theme.Info.Render(theme.Unseen)
	}
	return m.glyph(v) + unseen + theme.Text.Render(v.TaskKey) + " " + theme.Dim.Render(v.Branch)
}

// miniSessions is the always-visible SESSIONS list at the bottom of the sidebar.
func (m *Model) miniSessions(w int) []string {
	out := []string{theme.Dim.Render(strings.Repeat("─", w)), theme.Dim.Render("SESSIONS")}
	if len(m.live) == 0 {
		return append(out, theme.Dim.Render("No sessions yet"))
	}
	for i, v := range m.live {
		if i == 9 {
			out = append(out, theme.Dim.Render(fmt.Sprintf("+%d more (w)", len(m.live)-9)))
			break
		}
		line := m.sessionLine(v)
		if v.ID == m.current {
			line = lipgloss.NewStyle().Foreground(theme.Accent).Render(theme.SelectBar) + line
		} else {
			line = " " + line
		}
		out = append(out, line)
	}
	return out
}

func (m *Model) liveFor(key string) (string, bool) {
	for _, v := range m.live {
		if v.TaskKey == key && v.EnvID == m.env.ID && v.State.Live() {
			return v.ID, true
		}
	}
	return "", false
}

func (m *Model) glyphFor(id string) string {
	for _, v := range m.live {
		if v.ID == id {
			return m.glyph(v)
		}
	}
	return ""
}

// glyph is the activity indicator (tui-spec § Visual identity).
func (m *Model) glyph(v sessions.View) string {
	switch {
	case v.State == session.Crashed:
		return theme.Bad.Render(theme.Crashed)
	case !v.State.Live():
		return theme.Dim.Render(theme.Suspended)
	case v.Activity == session.NeedsAttention:
		return theme.Warning.Render(theme.Attention)
	case v.Activity == session.Working:
		return theme.Good.Render(theme.Working)
	default:
		return theme.Dim.Render(theme.IdleGlyph)
	}
}

func activityLabel(v sessions.View) string {
	switch {
	case v.State == session.Crashed:
		code := 0
		if v.ExitCode != nil {
			code = *v.ExitCode
		}
		return fmt.Sprintf("crashed (%d)", code)
	case !v.State.Live():
		return string(v.State)
	case v.Activity == session.Unknown || v.Activity == "":
		return "starting"
	}
	return string(v.Activity)
}

func (m *Model) workspace(w, h int) string {
	iw, ih := w-2, h-2
	v, hasSession := m.currentView()
	focused := m.focus == focusWorkspace || m.mode == modeTERM

	var ctxLeft, ctxRight string
	if hasSession {
		ctxLeft = theme.Text.Bold(true).Render(v.TaskKey)
		if v.TaskTitle != "" {
			ctxLeft += theme.Dim.Render(" · ") + theme.Text.Render(v.TaskTitle)
		}
		ctxRight = m.glyph(v) + " " + theme.Dim.Render(activityLabel(v))
	} else {
		ctxLeft = theme.Text.Render("No session selected")
		if m.hasEnv {
			ctxRight = theme.Dim.Render(truncLeft(m.env.Path, max(iw-lipgloss.Width(ctxLeft)-2, 8)))
		}
	}
	lines := []string{spread(ctxLeft, " "+ctxRight, iw)}
	lines = append(lines, tabRows(WorkspaceTabs, m.workspaceTab, iw)[0])
	lines = append(lines, theme.Dim.Render(strings.Repeat("─", iw)))
	rest := ih - len(lines)

	switch {
	case !hasSession:
		lines = append(lines, strings.Split(place(iw, rest, m.workspaceHint()), "\n")...)
	case m.workspaceTab != 0:
		msg := theme.Dim.Render(WorkspaceTabs[m.workspaceTab] + " arrives in a later milestone (Plan M4 · Context/Changes/Activity M5).")
		lines = append(lines, strings.Split(place(iw, rest, msg), "\n")...)
	default:
		lines = append(lines, m.terminalLines(v, iw, rest)...)
	}
	return theme.Pane(focused).Render(box(lines, iw, ih))
}

func (m *Model) workspaceHint() string {
	if m.sidebarTab == 0 && m.taskIdx < len(m.tasks) {
		t := m.tasks[m.taskIdx]
		return theme.Text.Bold(true).Render(t.Key) + " " + theme.Text.Render(t.Title) + "\n" +
			theme.Dim.Render(t.Worktree.Branch) + "\n\n" + theme.Info.Render("⏎ start / resume session")
	}
	return theme.Dim.Render("Select a task and press ⏎, or press n for a new scratch task.") + "\n\n" +
		theme.Dim.Render("Jira tickets arrive in M3")
}

// terminalLines renders the PTY screen, dimmed with a footer once it ended.
func (m *Model) terminalLines(v sessions.View, w, h int) []string {
	content := strings.Split(m.frame.Content, "\n")
	ended := !v.State.Live()
	if ended {
		for i, l := range content {
			content[i] = theme.Dim.Render(ansi.Strip(l))
		}
		code := 0
		if v.ExitCode != nil {
			code = *v.ExitCode
		}
		footer := theme.Warning.Render(fmt.Sprintf(" Session %s (code %d) · ⏎ resume · x close ", v.State, code))
		if h > 0 {
			for len(content) < h {
				content = append(content, "")
			}
			content = content[:h]
			content[h-1] = footer
		}
	}
	out := make([]string, h)
	for i := 0; i < h; i++ {
		line := ""
		if i < len(content) {
			line = content[i]
		}
		// The emulator's lines may end with open styles; reset before padding.
		out[i] = line + "\x1b[0m"
	}
	return out
}

// ---------------------------------------------------------------- onboarding

func (m *Model) onboardingView() string {
	width := min(76, max(m.w-6, 30))
	inner := width - 6
	var b strings.Builder
	b.WriteString(theme.Title.Render(theme.Logo+" Welcome to Grimoire") + "\n\n")

	b.WriteString(theme.Text.Bold(true).Render("Tools") + "\n")
	if !m.toolsDone {
		b.WriteString(theme.Dim.Render("  checking…") + "\n")
	}
	for _, t := range m.tools {
		if t.OK() {
			b.WriteString(theme.Good.Render("  ✓ ") + t.Name + " " + theme.Dim.Render(t.Version) + "\n")
			continue
		}
		b.WriteString(theme.Bad.Render("  ✕ ") + t.Name + " " + theme.Bad.Render(t.Problem) + "\n")
		b.WriteString(theme.Dim.Render("    "+t.Fix) + "\n")
	}

	b.WriteString("\n" + theme.Text.Bold(true).Render("Register an environment") + "\n")
	switch m.reg.step {
	case regPlanning:
		b.WriteString(theme.Dim.Render("  Inspecting repository…") + "\n")
	case regWorking:
		b.WriteString(theme.Dim.Render("  Registering…") + "\n")
	case regConfirm:
		p := m.reg.plan
		row := func(k, v string) {
			b.WriteString("  " + theme.Dim.Render(fmt.Sprintf("%-15s", k)) + truncLeft(v, inner-17) + "\n")
		}
		row("Repository", p.Path)
		row("Environment id", p.ID)
		if p.DefaultBranch != "" {
			row("Default branch", p.DefaultBranch)
		}
		if p.ProjectExists {
			row("Data", ".grimoire/ already exists (kept as is)")
		} else {
			row("Creates", ".grimoire/ (project.yaml, memory/, tasks/)")
		}
		hint := "⏎ register · p other path"
		if m.reg.cancelable {
			hint += " · esc cancel"
		} else {
			hint += " · q quit"
		}
		b.WriteString("\n" + theme.Info.Render("  "+hint) + "\n")
	case regPath:
		b.WriteString("  " + m.reg.input.View() + "\n")
		b.WriteString(theme.Info.Render("  ⏎ check · esc back") + "\n")
	}
	if m.reg.err != "" {
		b.WriteString("\n" + strings.Join(wrap(theme.Bad.Render(m.reg.err), inner), "\n") + "\n")
	}
	return theme.Pane(true).Padding(1, 2).Width(width).Render(strings.TrimRight(b.String(), "\n"))
}

// ---------------------------------------------------------------- modals

func (m *Model) modalView() string {
	switch m.modal {
	case modalHelp:
		return theme.Modal().Render(m.helpView())
	case modalSwitcher:
		var b strings.Builder
		b.WriteString(theme.Title.Render("Environments") + "\n\n")
		for i, e := range m.envs {
			b.WriteString(selectRow(i == m.switcherIdx, envLabel(e.ID, m.hasEnv && e.ID == m.env.ID)) + "\n")
		}
		b.WriteString(selectRow(m.switcherIdx == len(m.envs), theme.Info.Render("+ Register new…")) + "\n")
		b.WriteString("\n" + theme.Dim.Render("↑↓ move · ⏎ select · esc close"))
		return theme.Modal().Render(b.String())
	case modalExclude:
		p := m.reg.plan
		var b strings.Builder
		b.WriteString(theme.Title.Render("Hide .grimoire/ from git?") + "\n\n")
		b.WriteString(theme.Text.Render("Grimoire will append this line to") + "\n")
		b.WriteString(theme.Info.Render(p.ExcludeFile) + "\n\n")
		b.WriteString(theme.Good.Render("  + "+environments.ExcludePattern) + "\n\n")
		b.WriteString(theme.Dim.Render("Local to your clone. .gitignore is never touched.") + "\n\n")
		b.WriteString(theme.KeyHint.Render("y") + theme.Dim.Render(" approve · ") +
			theme.KeyHint.Render("n") + theme.Dim.Render(" skip · esc back"))
		return theme.Modal().Render(b.String())
	case modalNewTask:
		var b strings.Builder
		b.WriteString(theme.Title.Render("New scratch task") + "\n\n")
		b.WriteString(m.newKey.View() + "\n" + m.newTitle.View() + "\n\n")
		b.WriteString(theme.Dim.Render("Creates a worktree + branch and starts a session.") + "\n")
		if m.newErr != "" {
			b.WriteString(theme.Bad.Render(m.newErr) + "\n")
		}
		b.WriteString("\n" + theme.Dim.Render("tab next field · ⏎ create · esc cancel"))
		return theme.Modal().Width(min(64, m.w-4)).Render(b.String())
	case modalSessions:
		var b strings.Builder
		b.WriteString(theme.Title.Render("Sessions") + "\n\n")
		for i, v := range m.live {
			label := m.sessionLine(v)
			if v.EnvID != m.env.ID {
				label += theme.Dim.Render(" (" + v.EnvID + ")")
			}
			b.WriteString(selectRow(i == m.modalIdx, label) + "\n")
		}
		b.WriteString("\n" + theme.Dim.Render("↑↓ move · ⏎ open · esc close"))
		return theme.Modal().Render(b.String())
	case modalQuit:
		n := len(m.runningLive())
		var b strings.Builder
		b.WriteString(theme.Title.Render("Quit Grimoire?") + "\n\n")
		b.WriteString(theme.Text.Render(fmt.Sprintf("%d running session(s) will be terminated.", n)) + "\n")
		b.WriteString(theme.Dim.Render("Their conversations can be resumed next time.") + "\n\n")
		b.WriteString(theme.KeyHint.Render("y") + theme.Dim.Render(" quit · ") + theme.KeyHint.Render("n") + theme.Dim.Render(" cancel"))
		return theme.Modal().Render(b.String())
	case modalTerminate:
		v, _ := m.currentView()
		var b strings.Builder
		b.WriteString(theme.Title.Render("Terminate "+v.TaskKey+"?") + "\n\n")
		b.WriteString(theme.Dim.Render("The conversation can be resumed later.") + "\n\n")
		b.WriteString(theme.KeyHint.Render("y") + theme.Dim.Render(" terminate · ") + theme.KeyHint.Render("n") + theme.Dim.Render(" cancel"))
		return theme.Modal().Render(b.String())
	}
	return ""
}

func (m *Model) helpView() string {
	var b strings.Builder
	b.WriteString(theme.Title.Render("Keys · NAV mode") + "\n\n")
	for _, k := range keys.NAV {
		if k.Ready {
			b.WriteString(theme.KeyHint.Render(fmt.Sprintf("%-10s", k.Keys)) + " " + theme.Text.Render(k.Help) + "\n")
		} else {
			b.WriteString(theme.Dim.Render(fmt.Sprintf("%-10s %s (later)", k.Keys, k.Help)) + "\n")
		}
	}
	b.WriteString("\n" + theme.Title.Render("Keys · TERM mode") + theme.Dim.Render("  (prefix = "+m.opts.PrefixKey+")") + "\n\n")
	for _, k := range keys.TERM {
		b.WriteString(theme.KeyHint.Render(fmt.Sprintf("%-14s", "prefix "+k.Keys)) + " " + theme.Text.Render(k.Help) + "\n")
	}
	b.WriteString("\n" + theme.Dim.Render("esc close"))
	return b.String()
}

func envLabel(id string, current bool) string {
	if current {
		return theme.Text.Render(id) + " " + theme.Good.Render(theme.Health)
	}
	return theme.Text.Render(id)
}

func selectRow(selected bool, s string) string {
	if selected {
		return lipgloss.NewStyle().Foreground(theme.Accent).Render(theme.SelectBar) + theme.Selected.Render(s)
	}
	return " " + s
}

// ---------------------------------------------------------------- helpers

// tabRows renders tab labels, packing them greedily into rows of width w.
func tabRows(tabs []string, active, w int) []string {
	var rows []string
	cur, curW := "", 0
	for i, t := range tabs {
		label := theme.TabOff.Render(t)
		if i == active {
			label = theme.TabOn.Render(t)
		}
		lw := lipgloss.Width(t)
		sep := 0
		if curW > 0 {
			sep = 2
		}
		if curW > 0 && curW+sep+lw > w {
			rows = append(rows, cur)
			cur, curW, sep = "", 0, 0
		}
		cur += strings.Repeat(" ", sep) + label
		curW += sep + lw
	}
	if cur != "" {
		rows = append(rows, cur)
	}
	return rows
}

// fitRows pads or cuts lines to exactly n rows.
func fitRows(lines []string, n int) []string {
	if n <= 0 {
		return nil
	}
	if len(lines) > n {
		return lines[:n]
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines
}

// box fits lines into exactly w×h: truncates long lines with … and pads.
func box(lines []string, w, h int) string {
	out := make([]string, h)
	for i := 0; i < h; i++ {
		line := ""
		if i < len(lines) {
			line = lines[i]
		}
		if lipgloss.Width(line) > w {
			line = ansi.Truncate(line, w, "…")
		}
		out[i] = line + strings.Repeat(" ", max(w-lipgloss.Width(line), 0))
	}
	return strings.Join(out, "\n")
}

// spread puts left and right on one line of width w (left truncated if needed).
func spread(left, right string, w int) string {
	lw, rw := lipgloss.Width(left), lipgloss.Width(right)
	if lw+rw > w {
		left = ansi.Truncate(left, max(w-rw, 0), "…")
		lw = lipgloss.Width(left)
		if lw+rw > w {
			right = ansi.Truncate(right, w, "…")
			rw = lipgloss.Width(right)
			left, lw = "", 0
		}
	}
	return left + strings.Repeat(" ", max(w-lw-rw, 0)) + right
}

func wrap(s string, w int) []string {
	if w <= 0 {
		return nil
	}
	return strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n")
}

func place(w, h int, s string) string {
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, s)
}

// overlay draws box centered on top of frame.
func overlay(frame, box string, w, h int) string {
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	c := lipgloss.NewCanvas(w, h)
	c.Compose(lipgloss.NewLayer(frame))
	c.Compose(lipgloss.NewLayer(box).X(max((w-bw)/2, 0)).Y(max((h-bh)/2, 0)).Z(1))
	return c.Render()
}

// truncLeft keeps the end of s (the useful part of a path): "…/repo/name".
func truncLeft(s string, w int) string {
	if w <= 1 || ansi.StringWidth(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && ansi.StringWidth(string(r)) > w-1 {
		r = r[1:]
	}
	return "…" + string(r)
}
