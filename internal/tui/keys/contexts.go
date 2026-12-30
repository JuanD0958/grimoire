package keys

// Context is a place in the NAV UI whose key set differs from the others:
// the active sidebar tab, workspace tab and focus decide it. The TUI maps its
// model state to one of these; this package only holds the tables.
type Context int

// The NAV contexts. Global is the fallback and the source of the keys every
// context inherits.
const (
	Global Context = iota
	Tickets
	Sessions
	Plan
	Reader  // Context and Activity tabs with workspace focus
	Changes // Changes tab with workspace focus
	Workflows
	WorkflowPreview // Workflows tab with workspace focus
	Plugins
	Settings
	numContexts
)

// Hint is one NAV binding. Always build hints with keyed fields.
type Hint struct {
	ID      string   // stable name; Bar lists refer to it
	Keys    string   // as shown in the help overlay
	Help    string   // what it does in this context
	Short   string   // label on the status bar, e.g. "↑↓ move"
	Handles []string // key names (msg.String()) the context's handler handles for this hint; nil = display only
	Shadows []string // Global key names this hint overrides in this context
}

// Table is one context's bindings.
type Table struct {
	Name  string   // section title in the help overlay
	Hints []Hint   // every binding the context handles itself
	Bar   []string // IDs of the 3 to 5 hints shown on the status bar, in order; IDs resolve in Hints, then Global
}

var tables = [numContexts]Table{
	Global: {
		Name: "Global",
		Hints: []Hint{
			{ID: "move", Keys: "↑/↓ j/k", Help: "move in lists", Short: "↑↓ move", Handles: []string{"j", "k", "up", "down"}},
			{ID: "open", Keys: "enter", Help: "start / resume / open session", Short: "⏎ open", Handles: []string{"enter"}},
			{ID: "focus", Keys: "tab", Help: "cycle focus (drawer toggle when narrow)", Short: "tab focus", Handles: []string{"tab", "shift+tab"}},
			{ID: "sidebar", Keys: "1..5", Help: "switch sidebar tab", Handles: []string{"1", "2", "3", "4", "5"}},
			{ID: "wstab", Keys: "P C D A", Help: "Plan / Context / Changes / Activity tab", Handles: []string{"P", "C", "D", "A"}},
			{ID: "wscycle", Keys: "[ / ]", Help: "previous / next workspace tab", Handles: []string{"[", "]"}},
			{ID: "term", Keys: "t", Help: "terminal focus (TERM mode)", Short: "t terminal", Handles: []string{"t"}},
			{ID: "jump", Keys: "g", Help: "jump to the next session or task that needs you", Handles: []string{"g"}},
			{ID: "new", Keys: "n", Help: "new manual task", Short: "n new task", Handles: []string{"n"}},
			{ID: "finish", Keys: "d", Help: "finish task (mark done, clean up)", Short: "d finish", Handles: []string{"d"}},
			{ID: "sessions", Keys: "w", Help: "session switcher", Short: "w sessions", Handles: []string{"w"}},
			{ID: "next", Keys: "f", Help: "run next workflow stage", Short: "f next stage", Handles: []string{"f"}},
			{ID: "env", Keys: "e", Help: "environment switcher", Handles: []string{"e"}},
			{ID: "refresh-tickets", Keys: "R", Help: "refresh tickets", Short: "R refresh", Handles: []string{"R"}},
			{ID: "end", Keys: "x", Help: "terminate session / close ended", Short: "x end", Handles: []string{"x"}},
			{ID: "zoom", Keys: "z", Help: "zoom terminal", Handles: []string{"z"}},
			{ID: "help", Keys: "?", Help: "help", Short: "? help", Handles: []string{"?"}},
			{ID: "back", Keys: "esc", Help: "close modal / back", Handles: []string{"esc"}},
			{ID: "quit", Keys: "q", Help: "quit", Short: "q quit", Handles: []string{"q", "ctrl+c"}},
		},
		Bar: []string{"move", "open", "term", "next", "sessions"},
	},
	Tickets: {
		Name: "Tickets",
		Hints: []Hint{
			{ID: "filter", Keys: "/", Help: "filter tickets (esc clears)", Short: "/ filter", Handles: []string{"/"}},
			{ID: "group", Keys: "←/→ h/l", Help: "collapse / expand the selected group", Handles: []string{"left", "h", "right", "l"}},
			{ID: "group-enter", Keys: "enter", Help: "on a group header: expand / collapse; on a row: start or open it", Handles: []string{"enter"}, Shadows: []string{"enter"}},
		},
		Bar: []string{"move", "open", "filter", "new", "refresh-tickets"},
	},
	Sessions: {
		Name: "Sessions tab",
		// Display only: the keys are handled globally, listed here because
		// they are what the tab is for.
		Hints: []Hint{
			{ID: "s-open", Keys: "enter", Help: "resume or open the selected session"},
			{ID: "s-term", Keys: "t", Help: "send keys to the selected session (TERM mode)"},
			{ID: "s-end", Keys: "x", Help: "terminate a live session, or close an ended one"},
			{ID: "s-switch", Keys: "w", Help: "switch between live sessions"},
		},
		Bar: []string{"move", "open", "term", "end", "sessions"},
	},
	Plan: {
		Name: "Plan tab",
		Hints: []Hint{
			{ID: "stage", Keys: "↑/↓ j/k", Help: "select stage", Short: "↑↓ stage", Handles: []string{"j", "k", "up", "down"}, Shadows: []string{"j", "k", "up", "down"}},
			{ID: "scroll", Keys: "pgup/pgdn space", Help: "scroll the artifact (ctrl+u / ctrl+d too)", Handles: []string{"pgup", "pgdown", "space", "ctrl+u", "ctrl+d"}},
			{ID: "approve", Keys: "a", Help: "approve the stage (asks first when needed)", Short: "a approve", Handles: []string{"a"}},
			{ID: "reject", Keys: "r", Help: "reject the stage with a note", Short: "r reject", Handles: []string{"r"}},
			{ID: "skip", Keys: "s", Help: "skip an optional stage (asks first)", Short: "s skip", Handles: []string{"s"}},
			{ID: "adopt", Keys: "A", Help: "adopt a changed workflow (asks first)", Handles: []string{"A"}},
		},
		// s skip is left off the bar: it only works on an optional stage, and the
		// Plan view already offers it there (plan_guard_test). Same rule for the
		// Workflows bar below: keys that existing tests require the view to hide
		// when they would not work.
		Bar: []string{"stage", "approve", "reject", "next"},
	},
	Reader: {
		Name: "Context / Activity",
		Hints: []Hint{
			{ID: "scroll", Keys: "↑/↓ j/k", Help: "scroll", Short: "↑↓ scroll", Handles: []string{"j", "k", "up", "down"}, Shadows: []string{"j", "k", "up", "down"}},
			{ID: "page", Keys: "pgup/pgdn space", Help: "scroll a page (ctrl+u / ctrl+d too)", Handles: []string{"pgup", "pgdown", "space", "ctrl+u", "ctrl+d"}},
			{ID: "ends", Keys: "g/G", Help: "jump to the top / bottom (home / end too)", Short: "g/G ends", Handles: []string{"g", "G", "home", "end"}, Shadows: []string{"g"}},
			{ID: "refresh", Keys: "r", Help: "refresh this tab", Short: "r refresh", Handles: []string{"r"}},
		},
		Bar: []string{"scroll", "ends", "refresh", "focus"},
	},
	Changes: {
		Name: "Changes tab",
		Hints: []Hint{
			{ID: "move", Keys: "↑/↓ j/k", Help: "select a file or directory", Short: "↑↓ file", Handles: []string{"j", "k", "up", "down"}, Shadows: []string{"j", "k", "up", "down"}},
			{ID: "fold", Keys: "←/→ h/l enter", Help: "collapse or expand a directory", Short: "←→ fold", Handles: []string{"left", "h", "right", "l", "enter"}, Shadows: []string{"enter"}},
			{ID: "ends", Keys: "g/G", Help: "first / last row (home / end too)", Handles: []string{"g", "G", "home", "end"}, Shadows: []string{"g"}},
			{ID: "page", Keys: "pgup/pgdn space", Help: "scroll the file a page (ctrl+u / ctrl+d: half a page)", Short: "pgup/pgdn scroll", Handles: []string{"pgup", "pgdown", "space", "ctrl+u", "ctrl+d"}},
			{ID: "change", Keys: "} / {", Help: "next / previous change in the file", Short: "}{ change", Handles: []string{"}", "{"}},
			{ID: "viewed", Keys: "v", Help: "mark the file viewed (again to unmark)", Short: "v viewed", Handles: []string{"v"}},
			{ID: "unviewed", Keys: "u", Help: "next file not marked viewed", Short: "u unviewed", Handles: []string{"u"}},
			{ID: "tree-size", Keys: "+ / -", Help: "make the file list taller / shorter (= works as +)", Handles: []string{"+", "=", "-"}},
			{ID: "tree-hide", Keys: "m", Help: "hide the file list to give the file more room (again to show it)", Handles: []string{"m"}},
			{ID: "large", Keys: "o / c", Help: "large file: load the whole file / only its changes", Handles: []string{"o", "c"}},
			{ID: "refresh", Keys: "r", Help: "refresh this tab", Short: "r refresh", Handles: []string{"r"}},
			{ID: "ask", Keys: "@", Help: "put a reference to the file or directory in the task's session prompt (not sent)", Short: "@ ask", Handles: []string{"@"}},
			// The prefix key (ui.prefix_key, default ctrl+]) is read from the
			// settings, so it has no Handles entry; tab does the same globally.
			{ID: "leave", Keys: "prefix key / tab", Help: "back to the sidebar (the prefix key is ctrl+] unless ui.prefix_key says otherwise)"},
		},
		Bar: []string{"move", "change", "viewed", "ask", "focus"},
	},
	Workflows: {
		Name: "Workflows tab",
		Hints: []Hint{
			{ID: "move", Keys: "↑/↓ j/k", Help: "select a workflow", Short: "↑↓ move", Handles: []string{"j", "k", "up", "down"}, Shadows: []string{"j", "k", "up", "down"}},
			{ID: "preview", Keys: "enter", Help: "preview its stages", Short: "⏎ preview", Handles: []string{"enter"}, Shadows: []string{"enter"}},
			{ID: "wf-new", Keys: "n", Help: "new workflow", Short: "n new", Handles: []string{"n"}, Shadows: []string{"n"}},
			{ID: "wf-edit", Keys: "e", Help: "edit a custom workflow", Short: "e edit", Handles: []string{"e"}, Shadows: []string{"e"}},
			{ID: "wf-update", Keys: "U", Help: "update a built-in workflow to the shipped version", Short: "U update", Handles: []string{"U"}},
			{ID: "wf-audit", Keys: "a", Help: "audit the selected workflow against the rubric", Short: "a audit", Handles: []string{"a"}},
			{ID: "wf-override", Keys: "o", Help: "override a workflow for this repo", Short: "o override", Handles: []string{"o"}},
		},
		// n, e, a, o and U are left off the bar: whether they work depends on the
		// creator being configured, the selected row and pending updates, and
		// the view's own hint line already reflects that (workflow_creator_test,
		// workflow_pick_test). The help lists them.
		Bar: []string{"move", "preview", "focus"},
	},
	WorkflowPreview: {
		Name: "Workflows preview",
		Hints: []Hint{
			{ID: "stage", Keys: "↑/↓ j/k", Help: "select a stage", Short: "↑↓ stage", Handles: []string{"j", "k", "up", "down"}, Shadows: []string{"j", "k", "up", "down"}},
			{ID: "scroll", Keys: "pgup/pgdn space", Help: "scroll the preview (ctrl+u / ctrl+d too)", Short: "pgup/pgdn scroll", Handles: []string{"pgup", "pgdown", "space", "ctrl+u", "ctrl+d"}},
		},
		Bar: []string{"stage", "scroll", "focus"},
	},
	Plugins: {
		Name: "Plugins tab",
		Hints: []Hint{
			{ID: "move", Keys: "↑/↓ j/k", Help: "select a plugin", Short: "↑↓ move", Handles: []string{"j", "k", "up", "down"}, Shadows: []string{"j", "k", "up", "down"}},
			{ID: "analyze", Keys: "a", Help: "analyze this repo and recommend plugins", Short: "a analyze", Handles: []string{"a"}},
			{ID: "install", Keys: "i / enter", Help: "install the selected plugin (asks the scope)", Short: "i install", Handles: []string{"i", "enter"}, Shadows: []string{"enter"}},
			{ID: "scroll", Keys: "pgup/pgdn space", Help: "scroll the details (ctrl+u / ctrl+d too)", Handles: []string{"pgup", "pgdown", "space", "ctrl+u", "ctrl+d"}},
		},
		Bar: []string{"move", "analyze", "install"},
	},
	Settings: {
		Name: "Settings tab",
		Hints: []Hint{
			{ID: "test", Keys: "t / enter", Help: "test or activate the selected row", Short: "t test", Handles: []string{"t"}, Shadows: []string{"t"}},
			{ID: "rotate", Keys: "r", Help: "rotate the selected integration's token", Short: "r rotate", Handles: []string{"r"}},
			{ID: "remove", Keys: "d", Help: "remove the selected integration", Short: "d remove", Handles: []string{"d"}, Shadows: []string{"d"}},
		},
		Bar: []string{"move", "test", "rotate", "remove"},
	},
}

// ContextTable returns the bindings of a context.
func ContextTable(c Context) Table {
	if c < 0 || c >= numContexts {
		return tables[Global]
	}
	return tables[c]
}

// Contexts lists every context, Global first.
func Contexts() []Context {
	out := make([]Context, numContexts)
	for i := range out {
		out[i] = Context(i)
	}
	return out
}

// find resolves a hint ID in c's table, then in Global's.
func find(c Context, id string) (Hint, bool) {
	for _, tbl := range []Table{ContextTable(c), tables[Global]} {
		for _, h := range tbl.Hints {
			if h.ID == id {
				return h, true
			}
		}
	}
	return Hint{}, false
}

// BarHints returns the status-bar labels of context c, in order. The caller
// adds the fixed tail (help, quit).
func BarHints(c Context) []string {
	var out []string
	for _, id := range ContextTable(c).Bar {
		if h, ok := find(c, id); ok && h.Short != "" {
			out = append(out, h.Short)
		}
	}
	return out
}

// Shadowed reports whether context c overrides the Global hint h (one of
// its keys does something else in c).
func Shadowed(c Context, h Hint) bool {
	if c == Global {
		return false
	}
	for _, own := range ContextTable(c).Hints {
		for _, s := range own.Shadows {
			for _, k := range h.Handles {
				if s == k {
					return true
				}
			}
		}
	}
	return false
}
