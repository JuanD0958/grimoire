package tui

import (
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// R1.S7: when the last target no longer needs the user, the jump starts again
// from the first target instead of continuing after it.
func TestJumpNextRestartsWhenCursorVanishes(t *testing.T) {
	m := New(Options{})
	m.env, m.hasEnv = environment.Environment{ID: "e"}, true
	m.tasks = []task.Task{{Key: "A"}, {Key: "B"}, {Key: "C"}}
	req := []workflow.EvidenceRequest{{ID: "E1", Status: "open"}}
	m.waiting = map[string][]workflow.EvidenceRequest{"A": req, "B": req, "C": req}

	m.jumpNext()
	m.jumpNext()
	if m.jumpLast != "t:B" {
		t.Fatalf("after two jumps jumpLast = %q, want t:B", m.jumpLast)
	}
	delete(m.waiting, "B")
	m.jumpNext()
	if m.jumpLast != "t:A" {
		t.Errorf("jumpLast = %q after the cursor vanished, want t:A (the first target), not t:C", m.jumpLast)
	}
}
