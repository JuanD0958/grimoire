package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/onboarding"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/layout"
)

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

type tasksMsg struct {
	tasks   []task.Task
	history []sessions.View
	err     error
}

type openedMsg struct {
	id  string
	err error
}

type (
	noticeMsg     sessions.Notice
	frameMsg      struct{}
	pollMsg       struct{}
	polledMsg     struct{}
	resizedMsg    struct{}
	shutdownMsg   struct{}
	terminatedMsg struct{}
)

// ---------------------------------------------------------------- env commands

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

// ---------------------------------------------------------------- session commands

func (m *Model) tasksCmd() tea.Cmd {
	if m.opts.Sessions == nil || !m.hasEnv {
		return nil
	}
	s, ctx, env := m.opts.Sessions, m.ctx, m.env
	return func() tea.Msg {
		tasks, err := s.ListTasks(ctx, env)
		if err != nil {
			return tasksMsg{err: err}
		}
		hist, err := s.History(ctx, env)
		return tasksMsg{tasks: tasks, history: hist, err: err}
	}
}

// pumpCmd turns manager notices (output, exits) into messages, one at a time.
func (m *Model) pumpCmd() tea.Cmd {
	s, ctx := m.opts.Sessions, m.ctx
	return func() tea.Msg { return noticeMsg(s.WaitNotice(ctx)) }
}

func (m *Model) pollCmd() tea.Cmd {
	s := m.opts.Sessions
	return func() tea.Msg {
		s.Poll()
		return polledMsg{}
	}
}

// ensurePolling starts the hook-event poll loop (4 Hz) if it isn't running.
func (m *Model) ensurePolling() tea.Cmd {
	if m.polling || m.opts.Sessions == nil {
		return nil
	}
	m.polling = true
	return m.pollCmd()
}

func (m *Model) openCmd(t task.Task) tea.Cmd {
	s, ctx, env := m.opts.Sessions, m.ctx, m.env
	m.busy = "Starting " + t.Key + "…"
	return func() tea.Msg {
		id, err := s.Open(ctx, env, t)
		return openedMsg{id: id, err: err}
	}
}

func (m *Model) resumeCmd(key, id string) tea.Cmd {
	s, ctx, env := m.opts.Sessions, m.ctx, m.env
	m.busy = "Resuming " + key + "…"
	return func() tea.Msg {
		t, sess, err := s.Lookup(ctx, env, key, id)
		if err != nil {
			return openedMsg{err: err}
		}
		rid, err := s.Resume(ctx, env, t, sess)
		return openedMsg{id: rid, err: err}
	}
}

func (m *Model) createTaskCmd(key, title string) tea.Cmd {
	s, ctx, env := m.opts.Sessions, m.ctx, m.env
	m.busy = "Creating " + key + "…"
	return func() tea.Msg {
		t, err := s.CreateScratchTask(ctx, env, key, title)
		if err != nil {
			return openedMsg{err: err}
		}
		id, err := s.Open(ctx, env, t)
		return openedMsg{id: id, err: err}
	}
}

func (m *Model) terminateCmd(id string) tea.Cmd {
	s := m.opts.Sessions
	m.busy = "Stopping session…"
	return func() tea.Msg {
		_ = s.Terminate(id)
		return terminatedMsg{}
	}
}

func (m *Model) shutdownCmd() tea.Cmd {
	m.busy = "Stopping sessions…"
	if m.opts.Sessions == nil {
		return tea.Quit
	}
	s, stop := m.opts.Sessions, m.stop
	return func() tea.Msg {
		s.Shutdown()
		stop()
		return shutdownMsg{}
	}
}

// paneSizeFor returns the inner size of the terminal pane for the layout.
func (m *Model) paneSizeFor() ports.Size {
	l := m.layout()
	w := l.WorkspaceWidth
	if m.zoom || l.Mode == layout.Drawer {
		w = m.w
	}
	// pane border (2) · context header, tabs, divider (3)
	return ports.Size{Cols: max(w-2, 1), Rows: max(l.BodyHeight-2-3, 1)}
}

// relayout recomputes the terminal pane size and resizes every PTY if it
// changed (ioctl → command).
func (m *Model) relayout() tea.Cmd {
	if m.opts.Sessions == nil || m.w == 0 {
		return nil
	}
	if layout.Compute(m.w, m.h, false).Mode == layout.TooSmall {
		return nil
	}
	return m.resizeCmd(false)
}

func (m *Model) resizeCmd(force bool) tea.Cmd {
	size := m.paneSizeFor()
	if size == m.paneSize && !force {
		return nil
	}
	m.paneSize = size
	s := m.opts.Sessions
	return func() tea.Msg {
		s.Resize(size)
		time.Sleep(15 * time.Millisecond) // let programs redraw before the forced frame
		return resizedMsg{}
	}
}

func (m *Model) layout() layout.Layout {
	l := layout.Compute(m.w, m.h, m.drawerOpen)
	if m.zoom && l.Mode != layout.TooSmall {
		l.SidebarWidth, l.WorkspaceWidth = 0, m.w
	}
	return l
}
