// Package tui is the Bubble Tea presentation layer. It holds no business
// logic: every service call runs inside a tea.Cmd and comes back as a message.
// It never imports adapters (enforced by internal/archtest).
package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/onboarding"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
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

// Options wires the TUI to the application layer.
type Options struct {
	Envs       Environments
	Onboarding Onboarding
	Cwd        string
	Version    string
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
)

type focus int

const (
	focusSidebar focus = iota
	focusWorkspace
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

	w, h       int
	screen     screen
	modal      modal
	focus      focus
	drawerOpen bool
	sidebarTab int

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

	notice    string
	noticeErr bool
}

// New returns the root model.
func New(opts Options) *Model {
	ti := textinput.New()
	ti.Placeholder = "/path/to/your/repo"
	ti.Prompt = "› "
	m := &Model{opts: opts, ctx: context.Background()}
	m.reg.input = ti
	return m
}

// ---------------------------------------------------------------- messages

type startupMsg struct {
	envs   []environment.Environment
	res    environments.Resolution
	branch string
	err    error
}

type activatedMsg struct {
	envs   []environment.Environment
	env    environment.Environment
	branch string
	err    error
	notice string
}

type toolsMsg []onboarding.ToolCheck

type planMsg struct {
	plan      environments.RegisterPlan
	err       error
	fromInput bool
}

type registeredMsg struct {
	env      environment.Environment
	excluded bool
	err      error
}

// ---------------------------------------------------------------- commands

func (m *Model) startupCmd() tea.Cmd {
	envs, ctx, cwd := m.opts.Envs, m.ctx, m.opts.Cwd
	return func() tea.Msg {
		list, err := envs.List(ctx)
		if err != nil {
			return startupMsg{err: err}
		}
		res, err := envs.Resolve(ctx, cwd)
		if err != nil {
			return startupMsg{envs: list, err: err}
		}
		msg := startupMsg{envs: list, res: res}
		if res.Found() {
			msg.branch, _ = envs.Branch(ctx, res.Env)
		}
		return msg
	}
}

func (m *Model) toolsCmd() tea.Cmd {
	ob, ctx := m.opts.Onboarding, m.ctx
	return func() tea.Msg { return toolsMsg(ob.CheckTools(ctx)) }
}

func (m *Model) planCmd(path string, fromInput bool) tea.Cmd {
	envs, ctx := m.opts.Envs, m.ctx
	return func() tea.Msg {
		p, err := envs.PlanRegister(ctx, expandTilde(path))
		return planMsg{plan: p, err: err, fromInput: fromInput}
	}
}

func (m *Model) registerCmd(plan environments.RegisterPlan, approve bool) tea.Cmd {
	envs, ctx := m.opts.Envs, m.ctx
	return func() tea.Msg {
		env, err := envs.Register(ctx, plan, approve)
		return registeredMsg{env: env, excluded: approve || !plan.NeedsExclude, err: err}
	}
}

func (m *Model) activateCmd(id, notice string) tea.Cmd {
	envs, ctx := m.opts.Envs, m.ctx
	return func() tea.Msg {
		env, err := envs.Select(ctx, id)
		if err != nil {
			return activatedMsg{err: err}
		}
		list, err := envs.List(ctx)
		if err != nil {
			return activatedMsg{err: err}
		}
		branch, _ := envs.Branch(ctx, env)
		return activatedMsg{envs: list, env: env, branch: branch, notice: notice}
	}
}

// ---------------------------------------------------------------- update

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return tea.Batch(m.startupCmd(), m.toolsCmd()) }

func (m *Model) setNotice(s string, isErr bool) { m.notice, m.noticeErr = s, isErr }

func (m *Model) startRegister(cancelable bool) tea.Cmd {
	m.screen = screenOnboarding
	m.reg.step = regPlanning
	m.reg.err = ""
	m.reg.cancelable = cancelable
	return m.planCmd(m.opts.Cwd, false)
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.reg.input.SetWidth(max(min(m.w-16, 60), 10))
		return m, nil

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
		}
		return m, nil

	case activatedMsg:
		if msg.err != nil {
			m.setNotice(msg.err.Error(), true)
			return m, nil
		}
		m.envs, m.env, m.hasEnv, m.branch = msg.envs, msg.env, true, msg.branch
		m.screen = screenMain
		if msg.notice != "" {
			m.setNotice(msg.notice, false)
		}
		return m, nil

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
		notice := fmt.Sprintf("Registered %s", msg.env.ID)
		if !msg.excluded {
			notice += " · .grimoire/ is not excluded from git"
		}
		return m, m.activateCmd(msg.env.ID, notice)

	case tea.KeyPressMsg:
		return m.onKey(msg)
	}

	if m.screen == screenOnboarding && m.reg.step == regPath {
		var cmd tea.Cmd
		m.reg.input, cmd = m.reg.input.Update(msg)
		return m, cmd
	}
	return m, nil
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
	k := msg.String()
	if k == "ctrl+c" {
		return m, tea.Quit
	}
	switch m.modal {
	case modalHelp:
		if k == "esc" || k == "?" || k == "q" {
			m.modal = modalNone
		}
		return m, nil
	case modalExclude:
		switch k {
		case "y":
			m.reg.step = regWorking
			m.modal = modalNone
			return m, m.registerCmd(m.reg.plan, true)
		case "n":
			m.reg.step = regWorking
			m.modal = modalNone
			return m, m.registerCmd(m.reg.plan, false)
		case "esc":
			m.modal = modalNone
		}
		return m, nil
	case modalSwitcher:
		return m.onSwitcherKey(k)
	}

	if m.screen == screenOnboarding {
		return m.onOnboardingKey(msg)
	}
	if m.screen != screenMain {
		if k == "q" {
			return m, tea.Quit
		}
		return m, nil
	}

	switch k {
	case "q":
		// M1 has no live sessions, so nothing to confirm (J4 arrives in M2).
		return m, tea.Quit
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
	case "1", "2", "3", "4", "5":
		m.sidebarTab = int(k[0] - '1')
		m.focus = focusSidebar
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
		var cmd tea.Cmd
		m.reg.input, cmd = m.reg.input.Update(msg)
		return m, cmd
	}
	if k == "esc" && m.reg.cancelable {
		m.screen = screenMain
	}
	return m, nil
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
