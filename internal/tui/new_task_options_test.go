package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func TestNewTaskWorkflowOptions(t *testing.T) {
	list := []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global},
		{ID: "broken", Name: "Broken", Err: errors.New("bad yaml")},
		{ID: workflow.CreatorID, Name: "Workflow creator", Source: workflow.Protected},
		{ID: "my-flow", Name: "My flow", Source: workflow.Global, Custom: true, Default: true},
		{ID: "nameless"},
	}
	opts, def := newTaskWorkflowOptions(list)
	var ids []string
	for _, o := range opts {
		ids = append(ids, o.ID)
	}
	if got := strings.Join(ids, ","); got != "bug-fix,my-flow,nameless" {
		t.Errorf("options %s", got)
	}
	if def != 1 {
		t.Errorf("default index %d, want 1", def)
	}
	if opts[2].Name != "nameless" {
		t.Errorf("name falls back to the id, got %q", opts[2].Name)
	}

	opts, def = newTaskWorkflowOptions([]workflows.Summary{{ID: "a", Name: "A"}, {ID: "b", Name: "B"}})
	if len(opts) != 2 || def != 0 {
		t.Errorf("no default: %v %d", opts, def)
	}
	if opts, _ = newTaskWorkflowOptions(nil); len(opts) != 0 {
		t.Errorf("empty list: %v", opts)
	}
	if opts, _ = newTaskWorkflowOptions([]workflows.Summary{{ID: "x", Err: errors.New("e")}}); len(opts) != 0 {
		t.Errorf("only errored: %v", opts)
	}
}
