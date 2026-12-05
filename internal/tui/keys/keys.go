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
	{"enter", "start work / open session", false},
	{"tab", "cycle focus (drawer toggle when narrow)", true},
	{"1..5", "switch sidebar tab", true},
	{"t", "terminal focus (TERM mode)", false},
	{"w", "session switcher", false},
	{"f", "run next workflow stage", false},
	{"a / r", "approve / reject stage", false},
	{"e", "environment switcher", true},
	{"/", "filter list", false},
	{"R", "refresh tickets", false},
	{"x", "terminate session", false},
	{"?", "help", true},
	{"esc", "close modal / back", true},
	{"q", "quit", true},
}

// StatusHints is the short hint list in the status bar (NAV, no session).
const StatusHints = "↑↓ move · tab focus · 1-5 tabs · e env · ? help · q quit"
