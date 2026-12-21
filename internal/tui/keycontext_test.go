package tui_test

import (
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/tui"
	"github.com/JuanD0958/grimoire/internal/tui/keys"
)

// Sidebar tabs: 0 Tickets, 1 Sessions, 2 Workflows, 3 Plugins, 4 Settings.
// Workspace tabs: 0 Terminal, 1 Plan, 2 Context, 3 Changes, 4 Activity.
func TestKeyContext(t *testing.T) {
	m := newModel(registered())
	cases := []struct {
		name         string
		side, ws     int
		workspaceFoc bool
		want         keys.Context
	}{
		{"tickets", 0, 0, false, keys.Tickets},
		{"sessions", 1, 0, false, keys.Sessions},
		{"workflows list", 2, 0, false, keys.Workflows},
		{"workflows preview", 2, 0, true, keys.WorkflowPreview},
		{"plugins", 3, 0, false, keys.Plugins},
		{"settings", 4, 0, false, keys.Settings},
		{"plan, workspace focus", 0, 1, true, keys.Plan},
		{"plan shown, sidebar focus", 0, 1, false, keys.Tickets},
		{"context", 0, 2, true, keys.Reader},
		{"changes", 0, 3, true, keys.Changes},
		{"activity", 1, 4, true, keys.Reader},
		{"workflows with a workspace tab shown", 2, 1, false, keys.Global},
		{"plugins with a workspace tab shown", 3, 2, false, keys.Global},
		{"settings with a workspace tab shown", 4, 1, false, keys.Settings},
		{"terminal tab, workspace focus", 0, 0, true, keys.Tickets},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := tui.KeyContextAt(m, c.side, c.ws, c.workspaceFoc); got != c.want {
				t.Errorf("got %s, want %s", keys.ContextTable(got).Name, keys.ContextTable(c.want).Name)
			}
		})
	}
}

// R2.S1, R2.S2, R2.S3: the bar follows tab and focus and always ends with help and quit.
func TestNavHintsFollowContext(t *testing.T) {
	m := newModel(registered())
	settings := tui.NavHints(m, 4, 0, false)
	tickets := tui.NavHints(m, 0, 0, false)
	plan := tui.NavHints(m, 0, 1, true)
	for name, want := range map[string]struct{ got, sub string }{
		"settings": {settings, "r rotate"},
		"tickets":  {tickets, "/ filter"},
		"plan":     {plan, "a approve"},
	} {
		if !strings.Contains(want.got, want.sub) {
			t.Errorf("%s bar %q lacks %q", name, want.got, want.sub)
		}
		if !strings.HasSuffix(want.got, "? help · q quit") {
			t.Errorf("%s bar %q does not end with help and quit", name, want.got)
		}
	}
	if settings == tickets || tickets == plan {
		t.Errorf("bars should differ: %q / %q / %q", settings, tickets, plan)
	}
	if strings.Contains(settings, "finish") {
		t.Errorf("settings bar must not offer d as finish: %q", settings)
	}
}
