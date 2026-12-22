package tui

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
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
	if m.plan.confirm != nil && (m.mode != modeNAV || m.modal != modalNone) {
		m.plan.confirm = nil // a Plan-tab confirm doesn't outlive TERM mode or a modal
	}
	if m.busy != "" && m.modal == modalNone && m.mode == modeNAV {
		return m.onBusyKey(msg.String()) // a blocking action is in progress
	}
	if m.busy != "" && m.isFormModal() {
		// The form stays open while its action runs: no second submit, and
		// Esc cancels the action instead of closing the form.
		switch msg.String() {
		case "enter":
			return m, nil
		case "esc":
			m.pressEsc()
			return m, nil
		case "ctrl+c": // q types into the form, so ctrl+c is the way out
			if !m.bz.shutdown {
				m.quitBack, m.modal = m.modal, modalQuit
			}
			return m, nil
		}
	}
	if m.mode == modeTERM && m.modal == modalNone && m.screen == screenMain {
		return m.onTermKey(msg)
	}
	k := msg.String()
	switch m.modal {
	case modalHelp:
		switch k {
		case "esc", "?", "q":
			m.modal = modalNone
		case "j", "down":
			m.helpScroll++
		case "k", "up":
			m.helpScroll = max(m.helpScroll-1, 0)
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
			m.modal, m.quitBack = modalNone, modalNone
			m.cancelBusyAction() // before the sessions stop
			return m, m.shutdownCmd()
		case "n", "esc", "q":
			m.modal, m.quitBack = m.quitBack, modalNone // back to the form it covered
		}
		return m, nil
	case modalPreflight:
		return m.onPreflightKey(msg)
	case modalJiraForm:
		return m.onJiraFormKey(msg)
	case modalImport:
		return m.onImportKey(k)
	case modalRemoveJira:
		return m.onRemoveKey(k)
	case modalProjects:
		return m.onProjectsKey(k)
	case modalReject:
		return m.onRejectKey(msg)
	case modalFinish:
		return m.onFinishKey(k)
	case modalLinearForm:
		return m.onLinearFormKey(msg)
	case modalImportLinear:
		return m.onImportLinearKey(k)
	case modalGitHubForm:
		return m.onGitHubFormKey(msg)
	case modalSource:
		return m.onSourceKey(k)
	case modalPluginInstall:
		return m.onInstallKey(k)
	case modalBuiltinUpdate:
		return m.onBuiltinUpdateKey(k)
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
	if m.filtering {
		return m.onFilterKey(msg)
	}
	k := msg.String()
	if m.plan.confirm != nil && (m.workspaceTab != tabPlan || m.focus != focusWorkspace) {
		m.plan.confirm = nil // a pending Plan-tab confirm doesn't outlive the tab
	}
	if m.workspaceTab == tabPlan && m.focus == focusWorkspace {
		if mm, cmd, handled := m.onPlanKey(k); handled {
			return mm, cmd
		}
	}
	if m.workspaceTab == tabChanges && m.focus == focusWorkspace {
		if mm, cmd, handled := m.onChangesKey(k); handled {
			return mm, cmd
		}
	} else if m.workspaceTab >= tabContext && m.focus == focusWorkspace {
		if mm, cmd, handled := m.onWsKey(k); handled {
			return mm, cmd
		}
	}
	if m.sidebarTab == 2 && m.workspaceTab == 0 {
		if mm, cmd, handled := m.onWorkflowsKey(k); handled {
			return mm, cmd
		}
	}
	if m.sidebarTab == tabPlugins && m.workspaceTab == tabTerminal {
		if mm, cmd, handled := m.onPluginsKey(k); handled {
			return mm, cmd
		}
	}
	if m.sidebarTab == 4 {
		switch k {
		case "r", "d", "t":
			return m.onSettingsKey(k)
		}
	}
	switch k {
	case "q", "ctrl+c":
		if m.opts.Sessions != nil && m.opts.Sessions.LiveCount() > 0 {
			m.modal, m.quitBack = modalQuit, modalNone
			return m, nil
		}
		return m, m.shutdownCmd()
	case "?":
		m.modal = modalHelp
		m.helpScroll = 0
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
		switch m.sidebarTab {
		case 4:
			return m, m.settingsCmd()
		case 2:
			m.workspaceTab = 0
			return m, m.wfListCmd()
		case tabPlugins:
			m.workspaceTab = 0
			if !m.plug.loaded {
				return m, m.pluginsTabCmd()
			}
		}
	case "P", "C", "D", "A":
		return m, m.showTab(map[string]int{"P": tabPlan, "C": tabContext, "D": tabChanges, "A": tabActivity}[k])
	case "]", "[":
		d := map[string]int{"]": 1, "[": len(WorkspaceTabs) - 1}[k]
		return m, m.showTab((m.workspaceTab + d) % len(WorkspaceTabs))
	case "g":
		return m, m.jumpNext()
	case "d":
		return m, m.openFinish()
	case "f":
		return m, m.runNextStage()
	case "/":
		if m.sidebarTab == 0 {
			m.filtering = true
			m.filter.SetValue(m.filterApplied)
			m.filter.CursorEnd()
			return m, m.filter.Focus()
		}
	case "left", "h", "right", "l": // Tickets: collapse / expand a group
		if mm, cmd, handled := m.onTicketsKey(k); handled {
			return mm, cmd
		}
	case "R":
		return m, m.ticketsCmd(true)
	case "j", "down":
		m.moveCursor(1)
		return m, tea.Batch(m.scheduleDetail(), m.tabIfVisible())
	case "k", "up":
		m.moveCursor(-1)
		return m, tea.Batch(m.scheduleDetail(), m.tabIfVisible())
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
		if m.sidebarTab == 0 && m.filterApplied != "" {
			m.clearFilter()
			return m, m.scheduleDetail()
		}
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
		n := len(m.ticketRows())
		m.taskIdx = (m.taskIdx + d + n) % n
		m.cursorMoved = true
	case 4:
		if n := len(m.settingsRows()); n > 0 {
			m.set.idx = (m.set.idx + d + n) % n
		}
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
		return m.activateTicketRow()
	case 4:
		return m.activateSettingsRow()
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
	if m.opts.Tasks == nil || !m.hasEnv {
		return nil
	}
	m.modal = modalNewTask
	m.newErr = ""
	m.newFocus = 0
	m.newTitle.SetValue("")
	m.newDesc.SetValue("")
	m.newDesc.Blur()
	m.newWfOpts, m.newWfIdx = nil, 0
	if m.opts.Workflows != nil {
		m.newWfOpts, m.newWfIdx = newTaskWorkflowOptions(m.wft.list)
	}
	return m.newTitle.Focus()
}

// wfOption is one workflow offered by the new-task modal.
type wfOption struct {
	ID      string
	Name    string
	Default bool
}

// newTaskWorkflowOptions lists the workflows the new-task modal offers, in
// list order, without errored or protected entries, and the index of the
// default (the first entry when none is marked).
func newTaskWorkflowOptions(list []workflows.Summary) ([]wfOption, int) {
	var opts []wfOption
	def := -1
	for _, s := range list {
		if s.Err != nil || s.Source == workflow.Protected {
			continue
		}
		name := s.Name
		if name == "" {
			name = s.ID
		}
		if s.Default && def < 0 {
			def = len(opts)
		}
		opts = append(opts, wfOption{ID: s.ID, Name: name, Default: s.Default})
	}
	return opts, max(def, 0)
}

// newStops is the number of focus stops in the new-task modal.
func (m *Model) newStops() int {
	if len(m.newWfOpts) > 0 {
		return 3
	}
	return 2
}

// newWfID is the id to apply with Select: the selected workflow when it is
// not the default, and "" when the field is hidden or the default is selected
// (the task then gets the default as it always did, with no extra call).
func (m *Model) newWfID() string {
	if m.newWfIdx < len(m.newWfOpts) && !m.newWfOpts[m.newWfIdx].Default {
		return m.newWfOpts[m.newWfIdx].ID
	}
	return ""
}

func (m *Model) onNewTaskKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "tab", "shift+tab", "down", "up":
		n := m.newStops()
		if k := msg.String(); k == "shift+tab" || k == "up" {
			m.newFocus = (m.newFocus + n - 1) % n
		} else {
			m.newFocus = (m.newFocus + 1) % n
		}
		m.newTitle.Blur()
		m.newDesc.Blur()
		switch m.newFocus {
		case 0:
			return m, m.newTitle.Focus()
		case 1:
			return m, m.newDesc.Focus()
		}
		return m, nil
	case "left", "h", "right", "l":
		if m.newFocus == 2 && len(m.newWfOpts) > 0 {
			n := len(m.newWfOpts)
			if k := msg.String(); k == "left" || k == "h" {
				m.newWfIdx = (m.newWfIdx + n - 1) % n
			} else {
				m.newWfIdx = (m.newWfIdx + 1) % n
			}
			return m, nil
		}
	case "enter":
		title := strings.TrimSpace(m.newTitle.Value())
		if title == "" {
			m.newErr = "A title is required"
			return m, nil
		}
		m.newErr = "" // the modal stays open while the task is created
		return m, m.createManualCmd(title, strings.TrimSpace(m.newDesc.Value()), m.newWfID())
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
			return m, m.showTab(map[string]int{"P": tabPlan, "C": tabContext, "D": tabChanges, "A": tabActivity}[k])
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
	// Grimoire's scrollback (programs that don't scroll themselves).
	if st := m.frame.Scroll; !st.AltScreen && !st.Mouse {
		switch k {
		case "shift+pgup":
			m.scrollBy(max(m.paneSize.Rows-2, 1))
			return m, nil
		case "shift+pgdown":
			m.scrollBy(-max(m.paneSize.Rows-2, 1))
			return m, nil
		}
	}
	if m.scroll.off > 0 {
		m.scroll = scrollView{} // any key returns to the live screen
		if k == "esc" {
			return m, nil
		}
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

// newTaskOpen reports whether the new-task modal is showing, or the quit
// confirm opened over it while its action runs.
func (m *Model) newTaskOpen() bool {
	return m.modal == modalNewTask || (m.modal == modalQuit && m.quitBack == modalNewTask)
}
