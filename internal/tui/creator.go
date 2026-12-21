package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// Creator starts workflow-creator sessions (the creator service): it creates
// the ticketless task and stages its files; the session is opened here.
type Creator interface {
	Start(ctx context.Context, env environment.Environment, req workflow.CreatorRequest) (task.Task, error)
}

// startCreatorCmd creates the creator task and opens its session (I/O in a Cmd).
func (m *Model) startCreatorCmd(req workflow.CreatorRequest) tea.Cmd {
	cr, sess, env := m.opts.Creator, m.opts.Sessions, m.env
	return m.runBusy("Starting the workflow creator…", false, func(ctx context.Context) tea.Msg {
		tk, err := cr.Start(ctx, env, req)
		if err != nil {
			return openedMsg{err: err}
		}
		id, err := sess.StartNew(ctx, env, tk)
		return openedMsg{id: id, err: err}
	})
}
