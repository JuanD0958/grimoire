package tui_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"sort"
	"strconv"
	"testing"

	"github.com/JuanD0958/grimoire/internal/tui/keys"
)

// handler is a NAV key handler and the contexts whose tables describe it.
type handler struct {
	file, fn string
	contexts []keys.Context
	// skip lists keys the handler handles that no table lists, each with the
	// reason. Text-input and modal handlers are not scanned at all.
	skip map[string]string
}

var navHandlers = []handler{
	{"input.go", "onNavKey", []keys.Context{keys.Global, keys.Tickets, keys.Sessions}, map[string]string{
		"r": "forwarded to onSettingsKey, listed in the Settings table",
	}},
	{"plan.go", "onPlanKey", []keys.Context{keys.Plan}, nil},
	{"workspace_tabs.go", "onWsKey", []keys.Context{keys.Reader}, nil},
	{"changes_tab.go", "onChangesKey", []keys.Context{keys.Changes}, nil},
	{"workflows_tab.go", "onWorkflowsKey", []keys.Context{keys.Workflows, keys.WorkflowPreview}, nil},
	{"plugins_tab.go", "onPluginsKey", []keys.Context{keys.Plugins}, nil},
	{"settings.go", "onSettingsKey", []keys.Context{keys.Settings}, nil},
}

// handledKeys returns the string literals in `case` clauses of `switch k`
// statements inside fn. It does not see `if k == "x"` checks or the answers
// to a pending confirm (`k == "y"`); keep those out of the handlers' switches
// on purpose, or extend this scan.
func handledKeys(t *testing.T, file, fn string) map[string]bool {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	found := false
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != fn {
			continue
		}
		found = true
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			if id, ok := sw.Tag.(*ast.Ident); !ok || id.Name != "k" {
				return true
			}
			for _, c := range sw.Body.List {
				for _, e := range c.(*ast.CaseClause).List {
					if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						s, _ := strconv.Unquote(lit.Value)
						got[s] = true
					}
				}
			}
			return true
		})
	}
	if !found {
		t.Fatalf("%s: function %s not found; update navHandlers", file, fn)
	}
	return got
}

func sorted(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// R6: every key a NAV handler handles has a table entry, and every entry
// names a key its handler handles.
func TestKeyTablesMatchHandlers(t *testing.T) {
	for _, h := range navHandlers {
		handled := handledKeys(t, h.file, h.fn)
		listed := map[string]bool{}
		for _, c := range h.contexts {
			own := map[string]bool{}
			for _, hint := range keys.ContextTable(c).Hints {
				for _, k := range hint.Handles {
					listed[k] = true
					own[k] = true
					if !handled[k] {
						t.Errorf("%s: table %q lists key %q (%s) that %s does not handle", h.file, keys.ContextTable(c).Name, k, hint.ID, h.fn)
					}
				}
			}
		}
		for _, k := range sorted(handled) {
			if _, skipped := h.skip[k]; skipped {
				continue
			}
			if !listed[k] {
				t.Errorf("%s: %s handles key %q but no table lists it", h.file, h.fn, k)
			}
		}
		for k := range h.skip {
			if !handled[k] {
				t.Errorf("%s: stale skip entry %q (%s)", h.file, k, h.fn)
			}
		}
	}
}
