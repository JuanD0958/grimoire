package keys_test

import (
	"testing"

	"github.com/JuanD0958/grimoire/internal/tui/keys"
)

// R2.S4: three to five context bindings on every bar.
func TestBarHintsCount(t *testing.T) {
	for _, c := range keys.Contexts() {
		n := len(keys.BarHints(c))
		if n < 3 || n > 5 {
			t.Errorf("%s: %d bar hints, want 3 to 5", keys.ContextTable(c).Name, n)
		}
	}
}

// Every bar ID resolves and has a short label; IDs and keys are unique in a
// table; every hint explains itself.
func TestTablesWellFormed(t *testing.T) {
	for _, c := range keys.Contexts() {
		tbl := keys.ContextTable(c)
		ids := map[string]bool{}
		handled := map[string]string{}
		for _, h := range tbl.Hints {
			if h.ID == "" || h.Keys == "" || h.Help == "" {
				t.Errorf("%s: incomplete hint %+v", tbl.Name, h)
			}
			if ids[h.ID] {
				t.Errorf("%s: duplicate id %q", tbl.Name, h.ID)
			}
			ids[h.ID] = true
			for _, k := range h.Handles {
				if prev, dup := handled[k]; dup {
					t.Errorf("%s: key %q is in both %q and %q", tbl.Name, k, prev, h.ID)
				}
				handled[k] = h.ID
			}
		}
		if got := len(keys.BarHints(c)); got != len(tbl.Bar) {
			t.Errorf("%s: %d bar ids but %d resolved with a label", tbl.Name, len(tbl.Bar), got)
		}
	}
}

// R4.S1/S4: Settings overrides the global d, and Global is never shadowed.
func TestShadowed(t *testing.T) {
	var finish keys.Hint
	for _, h := range keys.ContextTable(keys.Global).Hints {
		if h.ID == "finish" {
			finish = h
		}
	}
	if !keys.Shadowed(keys.Settings, finish) {
		t.Error("d (finish task) should be shadowed on Settings")
	}
	if keys.Shadowed(keys.Tickets, finish) || keys.Shadowed(keys.Global, finish) {
		t.Error("d is not shadowed on Tickets or Global")
	}
}
