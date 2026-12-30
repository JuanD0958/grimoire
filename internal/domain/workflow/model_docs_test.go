package workflow

import (
	"os"
	"strings"
	"testing"
)

func readDoc(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile("../../../docs/" + rel)
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

// R4.S1, R8.S1: the decision and the limits of the per-stage model are
// written down, so they cannot be lost by editing the docs.
func TestModelDecisionStatesItsLimits(t *testing.T) {
	adr := readDoc(t, "decisions/0019-per-stage-model.md")
	engine := readDoc(t, "architecture/workflow-engine.md")
	limits := []string{
		"turn started by typing the stage command",
		"return to the session model",
		"ignored if the agent runs the skill itself",
		"inherits the model of the turn that launched it",
		"does not check that a model exists",
		"substitute another model without an error",
		"message.model",
		"subagents/",
	}
	for _, want := range limits {
		if !strings.Contains(adr, want) {
			t.Errorf("ADR-0019 lacks %q", want)
		}
	}
	for _, want := range []string{"stage model, else workflow default, else the user's `extra_args --model`, else the runtime default", "## Spike", "overrides.model"} {
		if !strings.Contains(adr, want) {
			t.Errorf("ADR-0019 lacks %q", want)
		}
	}
	// R8.S4: the precedence, and the same limits, in the engine doc.
	for _, want := range []string{
		"stage model, else workflow default, else the user's `extra_args --model`, else the runtime default",
		"`model: <value>`", "`invalid-model`", "`message.model`", "subagents/",
		"replies in the same stage return to the session model",
		"ignored if the agent runs the skill itself",
	} {
		if !strings.Contains(engine, want) {
			t.Errorf("workflow-engine.md lacks %q", want)
		}
	}
}
