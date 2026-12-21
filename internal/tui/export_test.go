package tui

import (
	"time"

	"github.com/JuanD0958/grimoire/internal/tui/keys"
)

// FormatElapsed exposes formatElapsed to the black-box tests.
func FormatElapsed(d time.Duration) string { return formatElapsed(d) }

// Both helpers copy the model by value so the caller's state is not touched;
// the copy shares maps and inputs, so use them only for read-only rendering.

// KeyContextAt reports the key context for a sidebar tab, workspace tab and
// focus, on a throwaway copy of the model's state.
func KeyContextAt(m *Model, sidebarTab, workspaceTab int, workspaceFocus bool) keys.Context {
	c := *m
	c.sidebarTab, c.workspaceTab = sidebarTab, workspaceTab
	c.focus = focusSidebar
	if workspaceFocus {
		c.focus = focusWorkspace
	}
	return c.keyContext()
}

// NavHints exposes the NAV status-bar text.
func NavHints(m *Model, sidebarTab, workspaceTab int, workspaceFocus bool) string {
	c := *m
	c.sidebarTab, c.workspaceTab = sidebarTab, workspaceTab
	c.focus = focusSidebar
	if workspaceFocus {
		c.focus = focusWorkspace
	}
	return c.navHints()
}
