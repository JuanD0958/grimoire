package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func (m *Model) startRegister(cancelable bool) tea.Cmd {
	m.screen = screenOnboarding
	m.mode = modeNAV
	m.reg.step = regPlanning
	m.reg.err = ""
	m.reg.cancelable = cancelable
	return m.planCmd(m.opts.Cwd, false)
}

func (m *Model) onPlan(msg planMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		m.reg.step = regPath
		if !msg.fromInput && errors.Is(msg.err, environments.ErrNotARepo) {
			m.reg.err = "The current directory isn't a git repository. Enter the path of one."
		} else {
			m.reg.err = msg.err.Error()
		}
		return m, m.reg.input.Focus()
	}
	m.reg.plan = msg.plan
	m.reg.err = ""
	m.reg.step = regConfirm
	m.reg.input.Blur()
	return m, nil
}

func (m *Model) onKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.busy != "" && m.modal == modalNone && m.mode == modeNAV {
		return m, nil // a blocking action is in progress
	}
	if m.mode == modeTERM && m.modal == modalNone && m.screen == screenMain {
		return m.onTermKey(msg)
	}
	k := msg.String()
	switch m.modal {
	case modalHelp:
		if k == "esc" || k == "?" || k == "q" {
			m.modal = modalNone
		}
		return m, nil
	case modalExclude:
		switch k {
		case "y", "n":
			m.reg.step = regWorking
			m.modal = modalNone
			return m, m.registerCmd(m.reg.plan, k == "y")
		case "esc":
			m.modal = modalNone
		}
		return m, nil
	case modalSwitcher:
		return m.onSwitcherKey(k)
	case modalNewTask:
		return m.onNewTaskKey(msg)
	case modalSessions:
		return m.onSessionsModalKey(k)
	case modalQuit:
		switch k {
		case "y", "enter":
			m.modal = modalNone
			return m, m.shutdownCmd()
		case "n", "esc", "q":
			m.modal = modalNone
		}
		return m, nil
	case modalTerminate:
		switch k {
		case "y", "enter":
			m.modal = modalNone
			return m, m.terminateCmd(m.current)
		case "n", "esc":
			m.modal = modalNone
		}
		return m, nil
	}

	if k == "ctrl+c" && m.screen != screenMain {
		return m, tea.Quit
	}
	switch m.screen {
	case screenOnboarding:
		return m.onOnboardingKey(msg)
	case screenMain:
		return m.onNavKey(msg)
	}
	if k == "q" {
		return m, tea.Quit
	}
	return m, nil
}

// ---------------------------------------------------------------- NAV

func (m *Model) onNavKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch k {
	case "q", "ctrl+c":
		if m.opts.Sessions != nil && m.opts.Sessions.LiveCount() > 0 {
			m.modal = modalQuit
			return m, nil
		}
		return m, m.shutdownCmd()
	case "?":
		m.modal = modalHelp
	case "e":
		m.modal = modalSwitcher
		m.switcherIdx = 0
		for i, e := range m.envs {
			if m.hasEnv && e.ID == m.env.ID {
				m.switcherIdx = i
			}
		}
	case "tab", "shift+tab":
		m.toggleFocus()
		return m, m.relayout()
	case "1", "2", "3", "4", "5":
		m.sidebarTab = int(k[0] - '1')
		m.focus = focusSidebar
	case "j", "down":
		m.moveCursor(1)
	case "k", "up":
		m.moveCursor(-1)
	case "enter":
		return m, m.activate()
	case "t":
		if v, ok := m.currentView(); ok && v.State.Live() {
			m.mode = modeTERM
			m.workspaceTab = 0
			return m, nil
		}
		return m, m.activate()
	case "n":
		return m, m.openNewTask()
	case "w":
		if len(m.live) > 0 {
			m.modal = modalSessions
			m.modalIdx = 0
		}
	case "x":
		if v, ok := m.currentView(); ok {
			if v.State.Live() {
				m.modal = modalTerminate
			} else {
				m.opts.Sessions.Dismiss(v.ID)
				m.current = ""
				m.frame = sessions.Frame{}
				m.refreshLive()
			}
		}
	case "z":
		m.zoom = !m.zoom
		return m, m.relayout()
	case "esc":
		m.notice = ""
	}
	return m, nil
}

func (m *Model) toggleFocus() {
	if m.narrow() {
		m.drawerOpen = !m.drawerOpen
		if m.drawerOpen {
			m.focus = focusSidebar
		} else {
			m.focus = focusWorkspace
		}
		return
	}
	if m.focus == focusSidebar {
		m.focus = focusWorkspace
	} else {
		m.focus = focusSidebar
	}
}

func (m *Model) moveCursor(d int) {
	switch m.sidebarTab {
	case 0:
		n := len(m.tasks) + 1
		m.taskIdx = (m.taskIdx + d + n) % n
	case 1:
		if n := len(m.envLive()) + len(m.history); n > 0 {
			m.sessIdx = (m.sessIdx + d + n) % n
		}
	}
}

// activate performs Enter on the selected sidebar item.
func (m *Model) activate() tea.Cmd {
	if m.opts.Sessions == nil || !m.hasEnv {
		return nil
	}
	switch m.sidebarTab {
	case 0:
		if m.taskIdx == len(m.tasks) {
			return m.openNewTask()
		}
		if m.taskIdx < len(m.tasks) {
			return m.openCmd(m.tasks[m.taskIdx])
		}
	case 1:
		live := m.envLive()
		if m.sessIdx < len(live) {
			return m.openView(live[m.sessIdx])
		}
		if i := m.sessIdx - len(live); i < len(m.history) {
			h := m.history[i]
			return m.resumeCmd(h.TaskKey, h.ID)
		}
	}
	return nil
}

// openView attaches to a live session, or resumes it if it has ended.
func (m *Model) openView(v sessions.View) tea.Cmd {
	if v.State.Live() {
		m.attach(v.ID)
		m.mode = modeTERM
		return m.resizeCmd(true)
	}
	return m.resumeCmd(v.TaskKey, v.ID)
}

func (m *Model) openNewTask() tea.Cmd {
	if m.opts.Sessions == nil || !m.hasEnv {
		return nil
	}
	m.modal = modalNewTask
	m.newErr = ""
	m.newFocus = 0
	keys := make([]string, len(m.tasks))
	for i, t := range m.tasks {
		keys[i] = t.Key
	}
	m.newKey.SetValue(task.NextLocalKey(keys))
	m.newKey.CursorEnd()
	m.newTitle.SetValue("")
	m.newTitle.Blur()
	return m.newKey.Focus()
}

func (m *Model) onNewTaskKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "tab", "shift+tab", "down", "up":
		m.newFocus = 1 - m.newFocus
		if m.newFocus == 0 {
			m.newTitle.Blur()
			return m, m.newKey.Focus()
		}
		m.newKey.Blur()
		return m, m.newTitle.Focus()
	case "enter":
		key := strings.ToUpper(strings.TrimSpace(m.newKey.Value()))
		if !task.ValidKey(key) {
			m.newErr = task.ErrInvalidKey{Key: key}.Error()
			return m, nil
		}
		m.modal = modalNone
		return m, m.createTaskCmd(key, strings.TrimSpace(m.newTitle.Value()))
	}
	return m.updateInputs(msg)
}

func (m *Model) onSessionsModalKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.live)
	switch k {
	case "esc", "w", "q":
		m.modal = modalNone
	case "j", "down":
		m.modalIdx = (m.modalIdx + 1) % max(n, 1)
	case "k", "up":
		m.modalIdx = (m.modalIdx - 1 + n) % max(n, 1)
	case "enter":
		m.modal = modalNone
		if m.modalIdx < n {
			return m, m.openView(m.live[m.modalIdx])
		}
	}
	return m, nil
}

func (m *Model) onSwitcherKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.envs) + 1 // + "Register new…"
	switch k {
	case "esc", "e", "q":
		m.modal = modalNone
	case "j", "down":
		m.switcherIdx = (m.switcherIdx + 1) % n
	case "k", "up":
		m.switcherIdx = (m.switcherIdx - 1 + n) % n
	case "enter":
		m.modal = modalNone
		if m.switcherIdx == len(m.envs) {
			return m, m.startRegister(true)
		}
		return m, m.activateCmd(m.envs[m.switcherIdx].ID, "")
	}
	return m, nil
}

func (m *Model) onOnboardingKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch m.reg.step {
	case regConfirm:
		switch k {
		case "enter":
			if m.reg.plan.NeedsExclude {
				m.modal = modalExclude
				return m, nil
			}
			m.reg.step = regWorking
			return m, m.registerCmd(m.reg.plan, false)
		case "p":
			m.reg.step = regPath
			m.reg.err = ""
			return m, m.reg.input.Focus()
		case "esc":
			if m.reg.cancelable {
				m.screen = screenMain
			}
		case "q":
			if !m.reg.cancelable {
				return m, tea.Quit
			}
		}
		return m, nil
	case regPath:
		switch k {
		case "enter":
			path := m.reg.input.Value()
			if path == "" {
				return m, nil
			}
			m.reg.step = regPlanning
			return m, m.planCmd(path, true)
		case "esc":
			if m.reg.plan.Path != "" {
				m.reg.step = regConfirm
				m.reg.input.Blur()
			} else if m.reg.cancelable {
				m.screen = screenMain
			}
			return m, nil
		}
		return m.updateInputs(msg)
	}
	if k == "esc" && m.reg.cancelable {
		m.screen = screenMain
	}
	return m, nil
}

// ---------------------------------------------------------------- TERM

// onTermKey routes keys in TERM mode: everything goes to the PTY except the
// prefix key and its chord (ADR-0011).
func (m *Model) onTermKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	v, ok := m.currentView()
	if !ok {
		m.mode = modeNAV
		return m, nil
	}
	if m.prefix {
		m.prefix = false
		switch k {
		case "esc":
			m.mode = modeNAV
		case "n", "p":
			return m, m.cycleSession(map[string]int{"n": 1, "p": -1}[k])
		case "z":
			m.zoom = !m.zoom
			return m, m.relayout()
		case "P", "C", "D", "A":
			m.mode = modeNAV
			m.workspaceTab = map[string]int{"P": 1, "C": 2, "D": 3, "A": 4}[k]
			m.focus = focusWorkspace
		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			if i := int(k[0] - '1'); i < len(m.live) {
				return m, m.openView(m.live[i])
			}
		case m.opts.PrefixKey:
			m.opts.Sessions.SendKey(m.current, toPortsKey(msg))
		}
		return m, nil
	}
	if k == m.opts.PrefixKey {
		m.prefix = true
		return m, nil
	}
	if !v.State.Live() {
		switch k {
		case "enter":
			return m, m.resumeCmd(v.TaskKey, v.ID)
		case "esc":
			m.mode = modeNAV
		}
		return m, nil
	}
	m.opts.Sessions.SendKey(m.current, toPortsKey(msg))
	return m, nil
}

func (m *Model) cycleSession(d int) tea.Cmd {
	n := len(m.live)
	if n == 0 {
		return nil
	}
	i := 0
	for j, v := range m.live {
		if v.ID == m.current {
			i = j
		}
	}
	next := m.live[(i+d+n)%n]
	m.attach(next.ID)
	return m.resizeCmd(true)
}

func toPortsKey(msg tea.KeyPressMsg) ports.Key {
	k := tea.Key(msg)
	return ports.Key{Code: k.Code, Text: k.Text, Mod: int(k.Mod)}
}
