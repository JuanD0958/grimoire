package sessions_test

import (
	"context"
	"errors"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// lateWorkflows lets the manager be built before the workflows service,
// which needs the fixture's home.
type lateWorkflows struct{ svc *workflows.Service }

func (l *lateWorkflows) Effective(ctx context.Context, env environment.Environment, key string) (*workflow.Effective, error) {
	return l.svc.Effective(ctx, env, key)
}

// GRIMOIRE-29: a workflow picked before the session starts must survive the
// session start, even though the caller passes the task it got from
// StartFromTicket (which predates the pick).
func TestSessionStartKeepsPickedWorkflow(t *testing.T) {
	ctx := context.Background()
	for _, resume := range []bool{false, true} {
		name := "new"
		if resume {
			name = "resume"
		}
		t.Run(name, func(t *testing.T) {
			late := &lateWorkflows{}
			f := setupWith(t, late)
			late.svc = workflows.New(f.home, f.home, f.home, "juan", nil)
			tk, err := f.tasks.StartFromTicket(ctx, f.env, ticket.Ticket{Key: "ESM-9", Title: "t", Type: "Story"}, tasks.StartOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if err := late.svc.Select(ctx, f.env, tk.Key, "bug-fix"); err != nil {
				t.Fatal(err)
			}
			if resume {
				id, err := f.m.StartNew(ctx, f.env, tk)
				if err != nil {
					t.Fatal(err)
				}
				waitScreen(t, f.m, id, "READY:new")
				if err := f.m.Terminate(id); err != nil {
					t.Fatal(err)
				}
				// restore the picked workflow, as a stale caller would not see it
				if err := late.svc.Select(ctx, f.env, tk.Key, "bug-fix"); err != nil {
					t.Fatal(err)
				}
			}
			id, err := f.m.Open(ctx, f.env, tk) // stale tk, as startCmd does
			if err != nil {
				t.Fatal(err)
			}
			v, err := late.svc.ForTask(ctx, f.env, tk.Key)
			if err != nil {
				t.Fatal(err)
			}
			if v.Workflow.ID != "bug-fix" {
				t.Errorf("workflow after session start = %q, want bug-fix", v.Workflow.ID)
			}
			// The fields spawn owns are still saved.
			if v.Task.LastSession != id || v.Task.Status != task.Active {
				t.Errorf("last_session=%q status=%q, want %q active", v.Task.LastSession, v.Task.Status, id)
			}
		})
	}
}

// failingGet fails GetTask and counts saves.
type failingGet struct {
	ports.TaskStore
	saves int
}

func (f *failingGet) GetTask(string, string) (task.Task, error) {
	return task.Task{}, errors.New("disk gone")
}

func (f *failingGet) SaveTask(repo string, t task.Task) error {
	f.saves++
	return f.TaskStore.SaveTask(repo, t)
}

// If the task can't be reloaded, the session still starts and the possibly
// stale task is not written back.
func TestSessionStartSkipsSaveWhenTaskUnreadable(t *testing.T) {
	ctx := context.Background()
	var fg *failingGet
	f := setupTasks(t, nil, func(s ports.TaskStore) ports.TaskStore {
		fg = &failingGet{TaskStore: s}
		return fg
	})
	tk, err := f.tasks.CreateManual(ctx, f.env, "x", "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.m.StartNew(ctx, f.env, tk)
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, f.m, id, "READY:new")
	if fg.saves != 0 {
		t.Errorf("stale task saved %d times", fg.saves)
	}
}
