package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/tui/keys"
	"github.com/JuanD0958/grimoire/internal/tui/layout"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

func (m *Model) narrow() bool {
	return layout.Compute(m.w, m.h, false).Mode == layout.Drawer
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render returns the full w×h frame as a string (also used by golden tests).
func (m *Model) render() string {
	if m.w == 0 || m.h == 0 {
		return ""
	}
	l := layout.Compute(m.w, m.h, m.drawerOpen)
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
		if m.branch != "" {
			envPart += theme.Dim.Render(" "+theme.Branch+" ") + theme.Info.Render(m.branch)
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
	left := theme.ModeNAV.Render("NAV") + " " + theme.Dim.Render(keys.StatusHints)
	if m.screen == screenOnboarding {
		left = theme.ModeNAV.Render("NAV") + " " + theme.Dim.Render("first run · ctrl+c quit")
	}
	right := ""
	if m.notice != "" {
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
	lines = append(lines, wrap(sidebarEmptyState(m.sidebarTab), iw)...)

	sessions := []string{
		theme.Dim.Render(strings.Repeat("─", iw)),
		theme.Dim.Render("SESSIONS"),
		theme.Dim.Render("No sessions yet"),
	}
	gap := ih - len(lines) - len(sessions)
	for i := 0; i < gap; i++ {
		lines = append(lines, "")
	}
	lines = append(lines, sessions...)
	return theme.Pane(m.focus == focusSidebar).Render(box(lines, iw, ih))
}

func sidebarEmptyState(tab int) string {
	switch tab {
	case 0:
		return theme.Dim.Render("No tickets yet. Jira integration arrives in M3.")
	case 1:
		return theme.Dim.Render("No sessions yet. Embedded coding sessions arrive in M2.")
	case 2:
		return theme.Dim.Render("Workflows arrive in M4.")
	case 3:
		return theme.Dim.Render("Plugin recommendations arrive in M7.")
	default:
		return theme.Dim.Render("Settings: edit ~/.grimoire/config/settings.yaml for now.")
	}
}

func (m *Model) workspace(w, h int) string {
	iw, ih := w-2, h-2
	ctxLeft := theme.Text.Render("No session selected")
	ctxRight := ""
	if m.hasEnv {
		ctxRight = theme.Dim.Render(truncLeft(m.env.Path, max(iw-lipgloss.Width(ctxLeft)-2, 8)))
	}
	lines := []string{
		spread(ctxLeft, " "+ctxRight, iw),
	}
	lines = append(lines, tabRows(WorkspaceTabs, 0, iw)...)
	lines = append(lines, theme.Dim.Render(strings.Repeat("─", iw)))
	rest := ih - len(lines)
	msg := theme.Dim.Render("Select a ticket to start work.") + "\n\n" +
		theme.Dim.Render("Sessions arrive in M2 · tickets in M3")
	lines = append(lines, strings.Split(place(iw, rest, msg), "\n")...)
	return theme.Pane(m.focus == focusWorkspace).Render(box(lines, iw, ih))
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
		var b strings.Builder
		b.WriteString(theme.Title.Render("Keys · NAV mode") + "\n\n")
		for _, k := range keys.NAV {
			line := fmt.Sprintf("%-10s %s", k.Keys, k.Help)
			if k.Ready {
				b.WriteString(theme.KeyHint.Render(fmt.Sprintf("%-10s", k.Keys)) + " " + theme.Text.Render(k.Help) + "\n")
			} else {
				b.WriteString(theme.Dim.Render(line+" (later)") + "\n")
			}
		}
		b.WriteString("\n" + theme.Dim.Render("esc close"))
		return theme.Modal().Render(b.String())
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
	}
	return ""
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
