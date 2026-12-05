package tui_test

import (
	"testing"

	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func TestWaitingForYou(t *testing.T) {
	fs := newFakeSessions()
	wf := newFakeWorkflows()
	wf.evidence = map[string][]workflow.EvidenceRequest{"LOCAL-1": {
		{ID: "E1", Status: "answered", Title: "old"},
		{ID: "E2", Status: "open", Title: "Run the stuck-orders query on staging"},
	}}
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "waiting for you: E2 Run the stuck-orders query")
	tm.Type("jj") // LOCAL-1
	tm.Type("P")
	waitAll(t, tm, "Waiting for you (1)", "E2")
	frame := finalFrame(t, tm)
	assertFrame(t, frame, 140, 44)
}
