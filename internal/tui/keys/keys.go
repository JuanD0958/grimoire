// Package keys defines the key bindings shown in the help overlay and the
// status bar. NAV-mode bindings live in contexts.go, one table per context.
package keys

// Binding is one key and what it does.
type Binding struct {
	Keys  string
	Help  string
	Ready bool // false = documented but not available yet in this milestone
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
