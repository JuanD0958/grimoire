// Package keys defines the NAV-mode key bindings shown in the help overlay
// and status bar. TERM mode and the prefix key arrive in M2.
package keys

// Binding is one key and what it does.
type Binding struct {
	Keys  string
	Help  string
	Ready bool // false = documented but not available yet in this milestone
}

// NAV lists NAV-mode bindings (tui-spec § NAV mode keybindings).
var NAV = []Binding{
	{"↑/↓ j/k", "move in lists", true},
	{"enter", "start / resume / open session", true},
	{"tab", "cycle focus (drawer toggle when narrow)", true},
	{"1..5", "switch sidebar tab", true},
	{"t", "terminal focus (TERM mode)", true},
	{"n", "new scratch task", true},
	{"w", "session switcher", true},
	{"f", "run next workflow stage", false},
	{"a / r", "approve / reject stage", false},
	{"e", "environment switcher", true},
	{"/", "filter list", false},
	{"R", "refresh tickets", false},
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

// StatusHints is the short hint list in the status bar (NAV).
const StatusHints = "↑↓ move · ⏎ open · t terminal · n new · w sessions · e env · ? help · q quit"
