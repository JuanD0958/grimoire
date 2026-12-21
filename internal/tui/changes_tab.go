package tui

import (
	tea "charm.land/bubbletea/v2"
)

// onChangesKey handles the keys of the Changes tab (workspace focus). It
// replaces the shared reader handler for this tab; keys.Changes lists what it
// handles (the drift test checks both sides).
func (m *Model) onChangesKey(k string) (tea.Model, tea.Cmd, bool) {
	s := m.ws.scroll[tabChanges]
	switch k {
	case "j", "down":
		s++
	case "k", "up":
		s--
	case "pgdown", "space", "ctrl+d":
		s += 10
	case "pgup", "ctrl+u":
		s -= 10
	case "g", "home":
		s = 0
	case "G", "end":
		s = 1 << 30
	case "r":
		return m, m.wsTabCmd(), true
	default:
		return m, nil, false
	}
	m.ws.scroll[tabChanges] = max(s, 0)
	return m, nil, true
}
