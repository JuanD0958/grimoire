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
