// Package tui is the Bubble Tea presentation layer. It holds no business
// logic: every service call that does I/O runs inside a tea.Cmd and comes
// back as a message. It never imports adapters (enforced by internal/archtest).
package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/onboarding"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Environments is the subset of the environments service the TUI uses.
type Environments interface {
	List(ctx context.Context) ([]environment.Environment, error)
	Resolve(ctx context.Context, cwd string) (environments.Resolution, error)
	PlanRegister(ctx context.Context, path string) (environments.RegisterPlan, error)
	Register(ctx context.Context, plan environments.RegisterPlan, approveExclude bool) (environment.Environment, error)
	Select(ctx context.Context, id string) (environment.Environment, error)
	Branch(ctx context.Context, env environment.Environment) (string, error)
}

// Onboarding is the subset of the onboarding service the TUI uses.
type Onboarding interface {
	CheckTools(ctx context.Context) []onboarding.ToolCheck
}

// Sessions is the subset of the session manager the TUI uses. Methods
// without a context are in-memory and safe to call from Update.
type Sessions interface {
	WaitNotice(ctx context.Context) sessions.Notice
	Poll() []sessions.TaskEvent
	TypeText(id, text string)
	Timeline(ctx context.Context, env environment.Environment, key string, limit int) ([]sessions.TimelineEntry, error)
	LastLaunch(ctx context.Context, env environment.Environment, t task.Task) (sessions.LaunchInfo, bool, error)
	LiveViews() []sessions.View
	LiveCount() int
	History(ctx context.Context, env environment.Environment) ([]sessions.View, error)
	Open(ctx context.Context, env environment.Environment, t task.Task) (string, error)
	StartNew(ctx context.Context, env environment.Environment, t task.Task) (string, error)
	Lookup(ctx context.Context, env environment.Environment, key, id string) (task.Task, session.Session, error)
	Resume(ctx context.Context, env environment.Environment, t task.Task, s session.Session) (string, error)
	Terminate(id string) error
	Dismiss(id string)
	Shutdown()
	Resize(size ports.Size)
	SendKey(id string, k ports.Key)
	Paste(id, text string)
	InsertReference(id, path string, from, to int) bool
	SendWheel(id string, x, y int, up bool)
	RenderScrolled(id string, offset int) (string, bool)
	SetVisible(id string)
	Render(id string, force bool) (sessions.Frame, bool)
}

// Options wires the TUI to the application layer.
type Options struct {
	Envs         Environments
	Onboarding   Onboarding
	Sessions     Sessions
	Tasks        Tasks
	Tickets      Tickets
	Integrations Integrations
	Workflows    Workflows
	// Creator starts workflow-creator sessions from the Workflows tab (n, e).
	// Nil disables those keys.
	Creator Creator
	// Auditor starts workflow-auditor sessions from the Workflows tab (a).
	// Nil disables that key.
	Auditor Auditor
	Plugins Plugins
	// SkillPreview renders a stage's generated skill (wired from the runtime adapter).
	SkillPreview func(workflow.Effective, workflow.Stage) string
	Cwd          string
	Version      string
	LogPath      string // shown in the help overlay
	// Mouse captures the wheel for sessions (settings ui.mouse).
	Mouse bool
	// SelectModifier is the key that bypasses mouse capture for text
	// selection in the user's terminal, e.g. "⌥" or "⇧".
	SelectModifier string
	PrefixKey      string // e.g. "ctrl+]"
	FPS            int
	// BusyDelay is how long an action runs before the status bar shows its
	// elapsed time (default 2s); BusyTick is the refresh interval (default 1s).
	BusyDelay, BusyTick time.Duration
}

type screen int

const (
	screenLoading screen = iota
	screenOnboarding
	screenMain
)

type modal int

const (
	modalNone modal = iota
	modalHelp
	modalSwitcher
	modalExclude
	modalNewTask
	modalSessions
	modalQuit
	modalTerminate
	modalPreflight
	modalJiraForm
	modalImport
	modalRemoveJira
	modalProjects
	modalReject
	modalFinish
	modalLinearForm
	modalImportLinear
	modalGitHubForm
	modalSource
	modalPluginInstall
	modalBuiltinUpdate
)

type focus int

const (
	focusSidebar focus = iota
	focusWorkspace
)

type inputMode int

const (
	modeNAV inputMode = iota
	modeTERM
)

type regStep int

const (
	regPlanning regStep = iota
	regConfirm
	regPath
	regWorking
)

// SidebarTabs are the sidebar tab names (tui-spec § Sidebar tabs).
var SidebarTabs = []string{"Tickets", "Sessions", "Workflows", "Plugins", "Settings"}

// WorkspaceTabs are the workspace tab names.
var WorkspaceTabs = []string{"Terminal", "Plan", "Context", "Changes", "Activity"}

// Model is the root Bubble Tea model.
type Model struct {
	opts Options
	ctx  context.Context
	stop context.CancelFunc

	w, h         int
	screen       screen
	modal        modal
	focus        focus
	mode         inputMode
	prefix       bool // prefix key pressed in TERM mode, waiting for the chord
	zoom         bool
	drawerOpen   bool
	sidebarTab   int
	workspaceTab int

	envs   []environment.Environment
	env    environment.Environment
	hasEnv bool
	branch string

	tools     []onboarding.ToolCheck
	toolsDone bool

	reg struct {
		step       regStep
		plan       environments.RegisterPlan
		input      textinput.Model
		err        string
		cancelable bool
	}
	switcherIdx int

	// tasks and sessions
	tasks       []task.Task
	taskIdx     int
	live        []sessions.View
	history     []sessions.View
	sessIdx     int
	modalIdx    int
	current     string // session shown in the Terminal tab
	frame       sessions.Frame
	paneSize    ports.Size
	framePend   bool
	polling     bool
	newTitle    textinput.Model
	newDesc     textinput.Model
	newFocus    int // 0 title, 1 description, 2 workflow (when shown)
	newErr      string
	newWfOpts   []wfOption // workflows offered by the new-task modal, captured on open
	newWfIdx    int
	busy        string // e.g. "Stopping sessions…"; see busy.go
	bz          busyInfo
	lastBusy    string // label of the action endBusy closed last
	quitBack    modal  // the form the quit confirm was opened over, if any
	attention   map[string]bool
	jumpLast    string // id of the last target the jump key opened (jump.go)
	lastFrameAt time.Time

	// tickets (M3)
	tick           tickets.List
	tickLoaded     bool
	tickLoading    bool
	filter         textinput.Model
	filtering      bool
	filterApplied  string
	groupCollapsed map[ticketGroup]bool // collapse state of the Tickets groups, for the session
	cursorMoved    bool                 // false until the user moves the cursor: data that arrives later keeps it on the first item
	autoRun        map[string]bool      // re-score tasks whose first stage starts when the session is ready
	details        map[string]ticket.Ticket
	detailErr      map[string]string
	detailSeq      int
	pf             tasks.Preflight
	pfChoice       workflows.Choice
	pfTicket       ticket.Ticket
	pfBranch       textinput.Model // branch-name editor in the start dialog
	pfEditing      bool            // the editor has focus
	pfChecking     bool            // a branch check is in flight
	pfSeq          int             // drops stale branchCheckMsgs
	pfDefault      string          // default branch of the new task
	pfDefaultCheck tasks.Check     // its "Branch" check, restored by esc
	pfNote         string          // one-line notice for a key that does not apply
	pfKeepPick     string          // workflow picked with w, carried across an r re-run
	set            settingsState
	plan           planState
	wft            wfTabState
	ws             wsState
	changesViewed  map[string]map[string]viewedMark      // task key -> path -> mark; in memory only
	chgLayout      changesLayout                         // the Changes tab's tree size, kept across tasks; in memory only
	hl             *hlCache                              // highlighted files of the Changes tab
	waiting        map[string][]workflow.EvidenceRequest // open evidence requests by task
	waitingSeeded  bool
	plug           pluginState
	fin            finishState

	notice     string
	noticeErr  bool
	helpScroll int
	scroll     scrollView
}

// New returns the root model.
func New(opts Options) *Model {
	if opts.PrefixKey == "" {
		opts.PrefixKey = "ctrl+]"
	}
	if opts.FPS <= 0 {
		opts.FPS = 30
	}
	if opts.BusyDelay <= 0 {
		opts.BusyDelay = defaultBusyDelay
	}
	if opts.BusyTick <= 0 {
		opts.BusyTick = defaultBusyTick
	}
	ctx, stop := context.WithCancel(context.Background())
	m := &Model{opts: opts, ctx: ctx, stop: stop, attention: map[string]bool{}, groupCollapsed: map[ticketGroup]bool{groupCompleted: true}}
	m.reg.input = textinput.New()
	m.reg.input.Placeholder = "/path/to/your/repo"
	m.reg.input.Prompt = "› "
	m.newTitle = textinput.New()
	m.newTitle.Prompt = "Title       › "
	m.newTitle.CharLimit = 120
	m.newDesc = textinput.New()
	m.newDesc.Prompt = "Description › "
	m.newDesc.CharLimit = 2000
	m.pfBranch = textinput.New()
	m.pfBranch.Prompt = "Branch › "
	m.pfBranch.CharLimit = 200
	m.filter = textinput.New()
	m.filter.Prompt = "/ "
	m.filter.Placeholder = "filter tickets"
	m.details = map[string]ticket.Ticket{}
	m.detailErr = map[string]string{}
	m.set = newSettingsState()
	m.plan = newPlanState()
	m.plug = newPluginState()
	m.hl = newHLCache()
	return m
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.startupCmd(), m.toolsCmd()}
	if m.opts.Sessions != nil {
		cmds = append(cmds, m.pumpCmd())
	}
	return tea.Batch(cmds...)
}

func (m *Model) setNotice(s string, isErr bool) { m.notice, m.noticeErr = s, isErr }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.reg.input.SetWidth(max(min(m.w-16, 60), 10))
		return m, m.relayout()

	case startupMsg:
		if msg.err != nil {
			m.setNotice(msg.err.Error(), true)
		}
		m.envs = msg.envs
		if len(m.envs) == 0 {
			return m, m.startRegister(false)
		}
		m.screen = screenMain
		if msg.res.Found() {
			m.env, m.hasEnv, m.branch = msg.res.Env, true, msg.branch
			return m, tea.Batch(m.tasksCmd(), m.ticketsCmd(false), m.settingsCmd(), m.wfListCmd())
		}
		return m, m.settingsCmd()

	case activatedMsg:
		if msg.err != nil {
			m.setNotice(msg.err.Error(), true)
			return m, nil
		}
		m.envs, m.env, m.hasEnv, m.branch = msg.envs, msg.env, true, msg.branch
		m.screen = screenMain
		m.taskIdx, m.sessIdx, m.cursorMoved = 0, 0, false
		m.tick, m.tickLoaded = tickets.List{}, false
		m.details, m.detailErr = map[string]ticket.Ticket{}, map[string]string{}
		if msg.notice != "" {
			m.setNotice(msg.notice, false)
		}
		m.wft = wfTabState{}
		m.plug = newPluginState()
		m.waiting, m.waitingSeeded, m.jumpLast = nil, false, ""
		return m, tea.Batch(m.tasksCmd(), m.ticketsCmd(false), m.settingsCmd(), m.wfListCmd())

	case toolsMsg:
		m.tools, m.toolsDone = msg, true
		return m, nil

	case planMsg:
		return m.onPlan(msg)

	case registeredMsg:
		m.modal = modalNone
		if msg.err != nil {
			m.reg.step = regPath
			m.reg.err = msg.err.Error()
			return m, m.reg.input.Focus()
		}
		notice := "Registered " + msg.env.ID
		if !msg.excluded {
			notice += " · .grimoire/ is not excluded from git"
		}
		return m, m.activateCmd(msg.env.ID, notice)

	case tasksMsg:
		if msg.err != nil {
			m.setNotice(msg.err.Error(), true)
		}
		id := m.cursorID()
		m.tasks, m.history = msg.tasks, msg.history
		m.refreshLive()
		m.placeCursor(id)
		keys := make([]string, len(m.tasks))
		for i, t := range m.tasks {
			keys[i] = t.Key
		}
		return m, m.waitingCmd(keys)

	case busyTickMsg:
		return m, m.onBusyTick(msg)

	case openedMsg:
		cancelled := m.endBusy(msg.err)
		if msg.err != nil {
			if msg.notCreated && m.newTaskOpen() {
				// Nothing was created: keep the modal and its fields, show
				// the error inside it, and let the user fix and retry.
				m.newErr = firstLine(msg.err.Error())
				if m.modal == modalQuit {
					m.modal, m.quitBack = modalNewTask, modalNone // back to the form the confirm covered
				}
				// A create that failed part-way may have left a task behind.
				return m, m.tasksCmd()
			}
			if m.newTaskOpen() {
				m.modal, m.quitBack = modalNone, modalNone // the task exists: a retry would create a second one
			}
			if cancelled {
				m.setCancelled()
			} else {
				m.setNotice(msg.err.Error(), true)
			}
			return m, m.tasksCmd()
		}
		m.modal = modalNone
		m.attach(msg.id)
		m.mode = modeTERM
		if msg.autoRunKey != "" {
			if m.autoRun == nil {
				m.autoRun = map[string]bool{}
			}
			m.autoRun[msg.autoRunKey] = true
		}
		return m, tea.Batch(m.tasksCmd(), m.ensurePolling(), m.resizeCmd(true), m.planTabCmd())

	case resizedMsg:
		return m, m.renderNow()

	case noticeMsg:
		return m.onNotice(sessions.Notice(msg))

	case frameMsg:
		m.framePend = false
		m.renderFrame(false)
		return m, nil

	case pollMsg:
		return m, m.pollCmd()

	case autoRunMsg:
		m.onAutoRunMsg(msg)
		return m, nil

	case polledMsg:
		m.refreshLive()
		evCmd := tea.Batch(m.onEvents(msg.events), m.autoRunTick())
		if m.opts.Sessions.LiveCount() == 0 {
			m.polling = false
			return m, evCmd
		}
		return m, tea.Batch(evCmd, tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return pollMsg{} }))

	case planMsg2:
		return m, m.onPlanMsg(msg)

	case wsMsg:
		return m, m.onWsMsg(msg)

	case changeLoadTickMsg:
		return m, m.onChangeLoadTick(msg)

	case changeViewMsg:
		m.onChangeViewMsg(msg)
		return m, nil

	case waitingMsg:
		return m, m.onWaitingMsg(msg)

	case builtinUpdatedMsg:
		return m, m.onBuiltinUpdated(msg)

	case pluginsMsg:
		return m, m.onPluginsMsg(msg)

	case inspectMsg:
		m.onInspectMsg(msg)
		return m, nil

	case installedMsg:
		m.onInstalledMsg(msg)
		return m, nil

	case finishInfoMsg:
		m.onFinishInfo(msg)
		return m, nil

	case finishedMsg:
		return m, m.onFinished(msg)

	case artifactMsg:
		m.onArtifactMsg(msg)
		return m, nil

	case reviewMsg:
		m.onReviewMsg(msg)
		return m, nil

	case auditReviewMsg:
		m.onAuditReviewMsg(msg)
		return m, nil

	case wfActionMsg:
		return m, m.onWfAction(msg)

	case scannedMsg:
		if len(msg.changed) == 0 {
			return m, nil
		}
		if msg.key == m.plan.key {
			for _, id := range msg.changed {
				delete(m.plan.artifact, id)
			}
		}
		m.setNotice(msg.key+": "+strings.Join(msg.changed, ", ")+" updated · Plan tab (P)", false)
		return m, m.planTabCmd()

	case wfOverrideMsg:
		return m, m.onWfOverride(msg)

	case wfListMsg:
		return m, m.onWfList(msg)

	case wfEffMsg:
		m.onWfEff(msg)
		return m, nil

	case terminatedMsg:
		m.endBusy(nil)
		m.refreshLive()
		m.renderFrame(true)
		return m, m.tasksCmd()

	case shutdownMsg:
		return m, tea.Quit

	case ticketsMsg:
		return m, m.onTicketsMsg(msg)

	case detailTickMsg:
		if row, ok := m.selectedRow(); ok && msg.seq == m.detailSeq && row.kind == rowTicket {
			return m, m.detailCmd(row.ticket.Key)
		}
		return m, nil

	case detailMsg:
		m.onDetailMsg(msg)
		return m, nil

	case preflightMsg:
		return m, m.onPreflightMsg(msg)

	case branchCheckMsg:
		m.onBranchCheckMsg(msg)
		return m, nil

	case settingsMsg:
		m.onSettingsMsg(msg)
		return m, nil

	case integrationDoneMsg:
		return m, m.onIntegrationDone(msg)

	case projectsMsg:
		m.onProjectsMsg(msg)
		return m, nil

	case autoBoundMsg:
		return m, m.onAutoBound(msg)

	case boundMsg:
		if msg.err != nil {
			m.setNotice(msg.err.Error(), true)
			return m, nil
		}
		m.setNotice("Saved ticket projects to project.yaml", false)
		return m, tea.Batch(m.settingsCmd(), m.ticketsCmd(true))

	case tea.PasteMsg:
		if m.mode == modeTERM && m.current != "" {
			m.opts.Sessions.Paste(m.current, msg.Content)
			return m, nil
		}
		return m.updateInputs(msg)

	case tea.KeyPressMsg:
		return m.onKey(msg)

	case tea.MouseWheelMsg:
		return m, m.onWheel(msg)

	case tea.MouseClickMsg, tea.MouseReleaseMsg, tea.MouseMotionMsg:
		return m, nil // only the wheel is used (Q-03)
	}
	return m.updateInputs(msg)
}

// updateInputs feeds non-key messages (cursor blink…) to focused inputs.
func (m *Model) updateInputs(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch {
	case m.modal == modalPreflight && m.pfEditing:
		m.pfBranch, cmd = m.pfBranch.Update(msg)
	case m.modal == modalNewTask && m.newFocus == 0:
		m.newTitle, cmd = m.newTitle.Update(msg)
	case m.modal == modalNewTask && m.newFocus == 1:
		m.newDesc, cmd = m.newDesc.Update(msg)
	case m.modal == modalReject:
		m.plan.note, cmd = m.plan.note.Update(msg)
	case m.modal == modalJiraForm:
		m.set.inputs[m.set.focus], cmd = m.set.inputs[m.set.focus].Update(msg)
	case m.modal == modalLinearForm:
		m.set.lin[m.set.linFocus], cmd = m.set.lin[m.set.linFocus].Update(msg)
	case m.modal == modalGitHubForm:
		m.set.gh, cmd = m.set.gh.Update(msg)
	case m.filtering:
		m.filter, cmd = m.filter.Update(msg)
	case m.screen == screenOnboarding && m.reg.step == regPath:
		m.reg.input, cmd = m.reg.input.Update(msg)
	}
	return m, cmd
}

func (m *Model) onNotice(n sessions.Notice) (tea.Model, tea.Cmd) {
	if n.Canceled {
		return m, nil
	}
	cmds := []tea.Cmd{m.pumpCmd()}
	if n.Exited != "" {
		m.refreshLive()
		if n.Exited == m.current {
			m.renderFrame(true)
			if m.mode == modeTERM {
				m.prefix = false
			}
		}
		for _, v := range m.live {
			if v.ID == n.Exited && v.State == session.Crashed {
				m.setNotice(v.TaskKey+" session crashed", true)
			}
		}
		cmds = append(cmds, m.tasksCmd())
	}
	if n.Output && !m.framePend && m.current != "" {
		m.framePend = true
		cmds = append(cmds, tea.Tick(time.Second/time.Duration(m.opts.FPS), func(time.Time) tea.Msg { return frameMsg{} }))
	}
	if n.Output {
		m.refreshUnseen()
	}
	return m, tea.Batch(cmds...)
}

// refreshLive reloads the in-memory live views and raises a notice when a
// background session newly needs attention.
func (m *Model) refreshLive() {
	if m.opts.Sessions == nil {
		return
	}
	m.live = m.opts.Sessions.LiveViews()
	for _, v := range m.live {
		need := v.Activity == session.NeedsAttention && v.State.Live()
		if need && !m.attention[v.ID] && v.ID != m.current {
			m.setNotice(theme.Attention+" "+v.TaskKey+" needs attention", false)
		}
		m.attention[v.ID] = need
	}
}

func (m *Model) refreshUnseen() {
	m.live = m.opts.Sessions.LiveViews()
}

// attach makes id the visible session.
func (m *Model) attach(id string) {
	m.current = id
	m.scroll = scrollView{}
	m.workspaceTab = 0
	m.opts.Sessions.SetVisible(id)
	m.refreshLive()
	m.renderFrame(true)
}

func (m *Model) renderFrame(force bool) {
	if m.current == "" || m.opts.Sessions == nil {
		return
	}
	if f, ok := m.opts.Sessions.Render(m.current, force); ok {
		m.frame = f
		m.lastFrameAt = time.Now()
		m.anchorScroll()
	}
}

func (m *Model) renderNow() tea.Cmd {
	m.renderFrame(true)
	return nil
}

func (m *Model) currentView() (sessions.View, bool) {
	for _, v := range m.live {
		if v.ID == m.current {
			return v, true
		}
	}
	return sessions.View{}, false
}

func (m *Model) envLive() []sessions.View {
	var out []sessions.View
	for _, v := range m.live {
		if !m.hasEnv || v.EnvID == m.env.ID {
			out = append(out, v)
		}
	}
	return out
}

func (m *Model) runningLive() []sessions.View {
	var out []sessions.View
	for _, v := range m.live {
		if v.State.Live() {
			out = append(out, v)
		}
	}
	return out
}

func (m *Model) clampCursors() {
	if n := len(m.ticketRows()); m.taskIdx >= n {
		m.taskIdx = n - 1
	}
	if n := len(m.envLive()) + len(m.history); m.sessIdx >= n {
		m.sessIdx = max(n-1, 0)
	}
}

// expandTilde expands a leading ~ (called inside commands, never in Update).
func expandTilde(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}
