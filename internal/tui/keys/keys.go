// Package keys defines the key bindings shown in the help overlay and the
// status bar.
package keys

// Binding is one key and what it does.
type Binding struct {
	Keys  string
	Help  string
	Ready bool // false = documented but not available yet in this milestone
}

// NAV lists NAV-mode bindings (tui-spec § NAV mode keybindings).
var NAV = []Binding{
	{"↑/↓ j/k", "move in lists (scroll in workspace tabs)", true},
	{"enter", "start / resume / open session", true},
	{"tab", "cycle focus (drawer toggle when narrow)", true},
	{"1..5", "switch sidebar tab", true},
	{"P C D A", "Plan / Context / Changes / Activity tab", true},
	{"[ / ]", "previous / next workspace tab", true},
	{"t", "terminal focus (TERM mode)", true},
	{"n", "new manual task (Workflows tab: new workflow)", true},
	{"d", "finish task (mark done, clean up)", true},
	{"w", "session switcher", true},
	{"f", "run next workflow stage", true},
	{"a / r / s", "approve / reject / skip stage (Plan tab; asks first when needed)", true},
	{"A", "adopt a changed workflow (Plan tab; asks first)", true},
	{"e", "environment switcher (Workflows tab: edit custom workflow)", true},
	{"/", "filter tickets", true},
	{"R", "refresh tickets", true},
	{"r", "refresh tab (Context/Changes/Activity)", true},
	{"x", "terminate session / close ended", true},
	{"z", "zoom terminal", true},
	{"?", "help", true},
	{"esc", "close modal / back", true},
	{"q", "quit", true},
}

// TERM lists prefix chords in TERM mode (tui-spec § Input modes).
var TERM = []Binding{
	{"esc", "back to NAV (session keeps running)", true},
	{"n / p", "next / previous session", true},
	{"1..9", "jump to session N", true},
	{"z", "zoom", true},
	{"P C D A", "Plan / Context / Changes / Activity tab", true},
	{"prefix", "send the prefix key itself", true},
}

// Scroll explains scrolling and selection in the Terminal tab.
var Scroll = []Binding{
	{"wheel", "scroll the session (full-screen agents scroll themselves)", true},
	{"pgup/pgdn", "scroll inside the session (fn+↑/↓ on a Mac laptop)", true},
	{"shift+pgup/dn", "Grimoire scrollback, for programs that don't scroll (esc returns)", true},
	{"⌥/⇧-drag", "select text while a session captures the mouse (settings ui.mouse: false turns capture off)", true},
}

// StatusHints is the short hint list in the status bar (NAV).
const StatusHints = "↑↓ move · ⏎ open · t terminal · f next stage · d finish · w sessions · ? help · q quit"
