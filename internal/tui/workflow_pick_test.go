package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func TestPreflightPicksWorkflowByType(t *testing.T) {
	fs := newFakeSessions()
	wf := newFakeWorkflows()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "ESM-130")
	tm.Type("j") // ESM-130, a Bug
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitAll(t, tm, "Start ESM-130", "bug-fix", "from type Bug", "w change")
	tm.Type("w") // → software-development
	waitAll(t, tm, "software-development")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "TERM")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if strings.Join(wf.selected, ",") != "ESM-130=software-development" {
		t.Errorf("selected %v", wf.selected)
	}
}

func TestBuiltinUpdatePrompt(t *testing.T) {
	wf := newFakeWorkflows()
	wf.updates = []ports.BuiltinStatus{{ID: wf.eff.ID, State: ports.BuiltinOutdated, Changed: []string{"stages/research/instructions.md"}}}
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "1 built-in workflow update(s)")
	tm.Type("3")
	waitAll(t, tm, "update", "U update")
	tm.Type("U")
	waitAll(t, tm, "Update built-in "+wf.eff.ID+"?", "unmodified older release", "stages/research/instructions.md")
	tm.Type("y")
	waitAll(t, tm, "Updated "+wf.eff.ID)
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.updated) != 1 || wf.updated[0] != wf.eff.ID {
		t.Errorf("updated %v", wf.updated)
	}
}

func customWorkflowsFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global, Custom: true, BuiltinClash: true},
		{ID: "my-flow", Name: "My flow", Source: workflow.Global, Custom: true},
		{ID: "software-development", Name: "Software Development", Source: workflow.Global, Default: true},
	}
	return wf
}

func TestWorkflowsTabCustomGolden(t *testing.T) {
	wf := customWorkflowsFake()
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "my-flow", "custom", "a built-in named bug-fix exists but your custom workflow", "precedence; rename yours to receive it")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "named my-flow") || strings.Contains(frame, "named software-development") {
		t.Errorf("notice for a non-clashing workflow:\n%s", frame)
	}
	assertFrame(t, frame, 160, 44)
	golden.RequireEqual(t, []byte(frame))
}

func protectedWorkflowsFake() *fakeWorkflows {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global},
		{ID: "software-development", Name: "Software Development", Source: workflow.Global, Default: true},
		{ID: workflow.CreatorID, Name: "Workflow creator", Source: workflow.Protected,
			Notice: "protected workflow: ignoring the folder with this id in this repository's workflows"},
	}
	return wf
}

// R7.S1, R7.S4, R7.S5, R7.S6 and R4.S3 (the notice under the row).
func TestWorkflowsTabProtectedGolden(t *testing.T) {
	wf := protectedWorkflowsFake()
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "workflow-creator", "built-in · protected", "ignoring the folder with this id")
	tm.Type("jj") // select the protected row
	waitAll(t, tm, "Workflow creator", "protected (read-only)", "read-only")
	frame := finalFrame(t, tm)
	for _, line := range strings.Split(frame, "\n") {
		// Only the list pane (up to its border): the inspect pane shares the line.
		if i := strings.Index(line, "workflow-creator "); i >= 0 {
			row, _, _ := strings.Cut(line[i:], "│")
			for _, tag := range []string{"global", "custom", "override", "local", "update"} {
				if strings.Contains(row, tag) {
					t.Errorf("protected row carries the %q tag: %q", tag, row)
				}
			}
		}
	}
	if strings.Contains(frame, "o override") {
		t.Errorf("o is offered for a protected workflow:\n%s", frame)
	}
	assertFrame(t, frame, 160, 44)
	golden.RequireEqual(t, []byte(frame))
}

// R7.S2: o is refused with a notice and nothing is scaffolded; other rows still work.
func TestProtectedOverrideKeyIsDisabled(t *testing.T) {
	wf := protectedWorkflowsFake()
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "built-in · protected")
	tm.Type("jj")
	waitAll(t, tm, "protected (read-only)")
	tm.Type("o")
	waitAll(t, tm, "workflow-creator is a protected built-in", "can't be overridden or copied")
	wf.mu.Lock()
	n := len(wf.scaffolded)
	wf.mu.Unlock()
	if n != 0 {
		t.Fatalf("ScaffoldOverride called %d time(s) for the protected workflow", n)
	}
	tm.Type("k") // software-development: the key works as before
	waitAll(t, tm, "o override for this repo")
	tm.Type("o")
	waitAll(t, tm, "Created /x/workflow.yaml")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if strings.Join(wf.scaffolded, ",") != "software-development" {
		t.Errorf("scaffolded %v", wf.scaffolded)
	}
}

// R7.S3: U on the protected row falls through to the existing "no update" notice.
func TestProtectedHasNoBuiltinUpdate(t *testing.T) {
	wf := protectedWorkflowsFake()
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "built-in · protected")
	tm.Type("jj")
	waitAll(t, tm, "protected (read-only)")
	tm.Type("U")
	waitAll(t, tm, "No built-in update for this workflow")
	_ = finalFrame(t, tm)
	wf.mu.Lock()
	defer wf.mu.Unlock()
	if len(wf.updated) != 0 {
		t.Errorf("updated %v", wf.updated)
	}
}

// R7.S3 with a shared-protocols update pending: U on the protected row must
// not open that update (review 2); the same key on another row still does.
func TestProtectedIgnoresTheSharedProtocolsUpdate(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.updates = []ports.BuiltinStatus{{ID: "_protocols", State: ports.BuiltinOutdated, Changed: []string{"checkpoints.md"}}}
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "built-in · protected", "shared protocols")
	tm.Type("jj")
	waitAll(t, tm, "protected (read-only)")
	tm.Type("U")
	waitAll(t, tm, "No built-in update for this workflow")
	if frame := finalFrame(t, tm); strings.Contains(frame, "Update built-in") {
		t.Fatalf("the protocols update opened on the protected row:\n%s", frame)
	}

	tm2 := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm2, "esm-api")
	tm2.Type("3")
	waitAll(t, tm2, "bug-fix")
	tm2.Type("U") // first row: the fallback to the shared protocols still works
	waitAll(t, tm2, "Update built-in _protocols?")
}
