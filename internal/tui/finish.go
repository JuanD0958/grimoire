package tui

import (
	"cmp"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

type finStep int

const (
	finLoading finStep = iota
	finChoose
	finConfirmWorktree
	finConfirmBranch
	finWorking
)

// finishState is the J5 "finish task" dialog.
type finishState struct {
	key      string
	step     finStep
	info     tasks.FinishInfo
	nudge    string // living specs reminder (non-blocking)
	err      string
	removeWT bool
}

type finishInfoMsg struct {
	key   string
	info  tasks.FinishInfo
	nudge string
	err   error
}

type finishedMsg struct {
	key     string
	summary string
	stopped string // session terminated before finishing
	err     error
}

// openFinish starts the finish dialog for the selected/attached task.
func (m *Model) openFinish() tea.Cmd {
	if m.opts.Tasks == nil || !m.hasEnv {
		return nil
	}
	key, ok := m.planTask()
	if !ok {
		m.setNotice("Select a task to finish (Tickets tab)", true)
		return nil
	}
	// The finished task moves to COMPLETED: keep the cursor with it, even if
	// the user never moved it (placeCursor otherwise resets to the first item).
	m.cursorMoved = true
	m.modal = modalFinish
	m.fin = finishState{key: key, step: finLoading}
	svc, wf, ctx, env := m.opts.Tasks, m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		info, err := svc.FinishInfo(ctx, env, key)
		nudge := ""
		// A task without workflow state has nothing approved, so there is no
		// reminder to show; ForTask would also write task.yaml for it.
		if wf != nil && err == nil && info.Task.Workflow != nil {
			if v, werr := wf.ForTask(ctx, env, key); werr == nil {
				nudge, _ = v.ArchiveNudge(true)
			}
		}
		return finishInfoMsg{key: key, info: info, nudge: nudge, err: err}
	}
}

func (m *Model) onFinishInfo(msg finishInfoMsg) {
	if msg.key != m.fin.key || m.modal != modalFinish {
		return
	}
	m.fin.info, m.fin.nudge, m.fin.step = msg.info, msg.nudge, finChoose
	if msg.err != nil {
		m.fin.err = msg.err.Error()
	}
}

func (m *Model) onFinishKey(k string) (tea.Model, tea.Cmd) {
	f := &m.fin
	info := f.info
	switch f.step {
	case finChoose:
		switch k {
		case "esc", "q", "n":
			m.modal = modalNone
		case "enter", "y":
			if f.err == "" {
				return m, m.runFinish(tasks.FinishOptions{})
			}
		case "w":
			if info.CanRemoveWorktree() && f.err == "" {
				f.step = finConfirmWorktree
			}
		case "b":
			if !info.WorktreeExists && info.Branch.Exists && f.err == "" {
				f.removeWT = false
				f.step = finConfirmBranch
			}
		}
	case finConfirmWorktree:
		switch k {
		case "y":
			f.removeWT = true
			if info.Branch.Exists {
				f.step = finConfirmBranch
				return m, nil
			}
			return m, m.runFinish(tasks.FinishOptions{RemoveWorktree: true})
		case "n", "esc":
			f.step = finChoose
		}
	case finConfirmBranch:
		switch k {
		case "y":
			return m, m.runFinish(tasks.FinishOptions{RemoveWorktree: f.removeWT, DeleteBranch: true, Force: info.AtRisk() != 0})
		case "n":
			return m, m.runFinish(tasks.FinishOptions{RemoveWorktree: f.removeWT})
		case "esc":
			f.step = finChoose
		}
	case finLoading, finWorking:
		if k == "esc" && f.step == finLoading {
			m.modal = modalNone
		}
	}
	return m, nil
}

func (m *Model) runFinish(o tasks.FinishOptions) tea.Cmd {
	m.fin.step = finWorking
	svc, sess, ctx, env, key, live := m.opts.Tasks, m.opts.Sessions, m.ctx, m.env, m.fin.key, m.fin.info.LiveSession
	return func() tea.Msg {
		if live != "" && sess != nil {
			if err := sess.Terminate(live); err != nil {
				return finishedMsg{key: key, err: err}
			}
		}
		summary, err := svc.Finish(ctx, env, key, o)
		return finishedMsg{key: key, summary: summary, stopped: live, err: err}
	}
}

func (m *Model) onFinished(msg finishedMsg) tea.Cmd {
	m.modal = modalNone
	if msg.stopped != "" && m.opts.Sessions != nil {
		m.opts.Sessions.Dismiss(msg.stopped)
		if m.current == msg.stopped {
			m.current = ""
			m.mode = modeNAV
		}
		m.refreshLive()
	}
	if msg.err != nil {
		m.setNotice(msg.key+": "+msg.err.Error(), true)
	} else {
		m.setNotice(msg.key+": "+msg.summary, false)
	}
	return tea.Batch(m.tasksCmd(), m.tabIfVisible())
}

func (m *Model) finishView() string {
	f := m.fin
	info := f.info
	t := info.Task
	var b strings.Builder
	b.WriteString(theme.Title.Render("Finish "+f.key) + "\n\n")
	if f.step == finLoading {
		b.WriteString(theme.Dim.Render("Checking the worktree and branch…"))
		return theme.Modal().Width(min(76, m.w-4)).Render(b.String())
	}
	if f.err != "" {
		b.WriteString(theme.Bad.Render(f.err) + "\n\n" + theme.Dim.Render("esc close"))
		return theme.Modal().Width(min(76, m.w-4)).Render(b.String())
	}
	if t.Title != "" {
		b.WriteString(theme.Text.Render(t.Title) + "\n\n")
	}
	b.WriteString(kv("Branch", theme.Info.Render(t.Worktree.Branch)) + "\n")
	b.WriteString(kv("", branchState(info.Branch, t.Worktree.Base, "")) + "\n")
	switch {
	case !info.WorktreeExists:
		b.WriteString(kv("Worktree", theme.Dim.Render("already removed")) + "\n")
	case len(info.Dirty) > 0:
		b.WriteString(kv("Worktree", theme.Warning.Render(fmt.Sprintf("%d uncommitted change(s)", len(info.Dirty)))) + "\n")
		for i, c := range info.Dirty {
			if i == 5 {
				b.WriteString(theme.Dim.Render(fmt.Sprintf("              … %d more", len(info.Dirty)-5)) + "\n")
				break
			}
			b.WriteString("              " + statusStyle(c.Code).Render(c.Code) + " " + c.Path + "\n")
		}
	default:
		b.WriteString(kv("Worktree", theme.Good.Render("clean")) + "\n")
	}
	if info.LiveSession != "" {
		b.WriteString("\n" + theme.Warning.Render("The task's session is running; it will be stopped first (resumable later).") + "\n")
	}
	if f.nudge != "" && f.step == finChoose {
		b.WriteString("\n" + theme.Warning.Render(f.nudge) + "\n")
	}
	b.WriteString("\n")
	switch f.step {
	case finChoose:
		b.WriteString(theme.Info.Render("⏎") + " mark done, keep the worktree\n")
		switch {
		case info.CanRemoveWorktree():
			b.WriteString(theme.Info.Render("w") + " mark done and remove the worktree…\n")
		case info.WorktreeExists:
			b.WriteString(theme.Dim.Render("w remove worktree: commit or stash the changes first") + "\n")
		case info.Branch.Exists:
			b.WriteString(theme.Info.Render("b") + " mark done and delete the branch…\n")
		}
		b.WriteString(theme.Dim.Render("esc cancel · artifacts in the task folder are always kept"))
	case finConfirmWorktree:
		b.WriteString(theme.Warning.Render("Remove the worktree?") + "\n")
		b.WriteString(theme.Dim.Render(truncLeft(t.Worktree.Path, min(70, m.w-10))) + "\n")
		b.WriteString(theme.Dim.Render("The branch stays unless you delete it in the next step.") + "\n\n")
		b.WriteString(theme.Info.Render("y") + " remove · " + theme.Info.Render("n") + " back")
	case finConfirmBranch:
		b.WriteString(theme.Warning.Render("Also delete the branch "+t.Worktree.Branch+"?") + "\n")
		switch risk := info.AtRisk(); {
		case risk > 0:
			b.WriteString(theme.Bad.Render(fmt.Sprintf("%d commit(s) are not on %s and not pushed; they will be lost.", risk, cmp.Or(info.Branch.Base, t.Worktree.Base))) + "\n")
		case risk < 0:
			b.WriteString(theme.Bad.Render("Can't tell whether its commits are on "+t.Worktree.Base+"; they may be lost.") + "\n")
		default:
			b.WriteString(theme.Dim.Render("Its commits are merged or pushed.") + "\n")
		}
		b.WriteString("\n" + theme.Info.Render("y") + " delete · " + theme.Info.Render("n") + " keep the branch · esc back")
	case finWorking:
		b.WriteString(theme.Info.Render("Finishing…"))
	}
	return theme.Modal().Width(min(76, m.w-4)).Render(b.String())
}
