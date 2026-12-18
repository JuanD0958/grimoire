package workflows_test

import (
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func TestSummaryEditable(t *testing.T) {
	cases := []struct {
		name string
		s    workflows.Summary
		ok   bool
		why  string
	}{
		{"custom", workflows.Summary{ID: "a", Source: workflow.Global, Custom: true}, true, ""},
		{"invalid custom", workflows.Summary{ID: "a", Source: workflow.Global, Custom: true, Err: errFake{}}, true, ""},
		{"built-in", workflows.Summary{ID: "a", Source: workflow.Global}, false, "a built-in"},
		{"protected", workflows.Summary{ID: "a", Source: workflow.Protected}, false, "protected built-in"},
		{"local", workflows.Summary{ID: "a", Source: workflow.Local}, false, "defined in this repository"},
		{"overridden custom", workflows.Summary{ID: "a", Source: workflow.Local, Overridden: true, Custom: true}, false, "overridden in this repository"},
	}
	for _, c := range cases {
		ok, why := c.s.Editable()
		if ok != c.ok || (c.why == "") != (why == "") || !strings.Contains(why, c.why) {
			t.Errorf("%s: %v %q", c.name, ok, why)
		}
	}
}

type errFake struct{}

func (errFake) Error() string { return "bad" }
