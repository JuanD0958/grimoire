package tui_test

import (
	"context"
	"sync"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// fakeSessions is an in-memory tui.Sessions: "sessions" just record keys.
type fakeSessions struct {
	mu       sync.Mutex
	tasks    []task.Task
	views    []sessions.View
	keys     []ports.Key
	pastes   []string
	shutdown bool
	size     ports.Size
	notices  chan sessions.Notice
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{
		tasks:   []task.Task{{Key: "LOCAL-1", Title: "First task", Worktree: task.Worktree{Branch: "task/local-1-first-task"}}},
		notices: make(chan sessions.Notice, 8),
	}
}

func (f *fakeSessions) WaitNotice(ctx context.Context) sessions.Notice {
	select {
	case n := <-f.notices:
		return n
	case <-ctx.Done():
		return sessions.Notice{Canceled: true}
	}
}
func (f *fakeSessions) Poll() bool { return false }
func (f *fakeSessions) LiveViews() []sessions.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sessions.View(nil), f.views...)
}
func (f *fakeSessions) LiveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, v := range f.views {
		if v.State.Live() {
			n++
		}
	}
	return n
}
func (f *fakeSessions) History(context.Context, environment.Environment) ([]sessions.View, error) {
	return nil, nil
}
func (f *fakeSessions) ListTasks(context.Context, environment.Environment) ([]task.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]task.Task(nil), f.tasks...), nil
}
func (f *fakeSessions) SuggestScratchKey(context.Context, environment.Environment) string {
	return "LOCAL-2"
}
func (f *fakeSessions) CreateScratchTask(_ context.Context, _ environment.Environment, key, title string) (task.Task, error) {
	t := task.Task{Key: key, Title: title, Worktree: task.Worktree{Branch: task.BranchName("task/", key, title)}}
	f.mu.Lock()
	f.tasks = append(f.tasks, t)
	f.mu.Unlock()
	return t, nil
}
func (f *fakeSessions) Open(_ context.Context, env environment.Environment, t task.Task) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "0000000" + string(rune('0'+len(f.views))) + "-0000-4000-8000-000000000000"
	f.views = append(f.views, sessions.View{ID: id, EnvID: env.ID, TaskKey: t.Key, TaskTitle: t.Title, Branch: t.Worktree.Branch, State: session.Running, Activity: session.Idle, Live: true})
	return id, nil
}
func (f *fakeSessions) Lookup(context.Context, environment.Environment, string, string) (task.Task, session.Session, error) {
	return task.Task{}, session.Session{}, nil
}
func (f *fakeSessions) Resume(_ context.Context, env environment.Environment, t task.Task, s session.Session) (string, error) {
	return f.Open(context.Background(), env, t)
}
func (f *fakeSessions) Terminate(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.views {
		if f.views[i].ID == id {
			f.views[i].State = session.Exited
		}
	}
	return nil
}
func (f *fakeSessions) Dismiss(string) {}
func (f *fakeSessions) Shutdown() {
	f.mu.Lock()
	f.shutdown = true
	f.mu.Unlock()
}
func (f *fakeSessions) Resize(s ports.Size) {
	f.mu.Lock()
	f.size = s
	f.mu.Unlock()
}
func (f *fakeSessions) SendKey(_ string, k ports.Key) {
	f.mu.Lock()
	f.keys = append(f.keys, k)
	f.mu.Unlock()
}
func (f *fakeSessions) Paste(_ string, text string) {
	f.mu.Lock()
	f.pastes = append(f.pastes, text)
	f.mu.Unlock()
}
func (f *fakeSessions) SetVisible(string) {}
func (f *fakeSessions) Render(id string, force bool) (sessions.Frame, bool) {
	return sessions.Frame{Content: "fake pty for " + id[:8] + "\n$ ", Cursor: ports.Cursor{X: 2, Y: 1, Visible: true}}, true
}

func (f *fakeSessions) typed() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b []rune
	for _, k := range f.keys {
		if k.Text != "" {
			b = append(b, []rune(k.Text)...)
		}
	}
	return string(b)
}
