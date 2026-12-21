package tui

import "github.com/JuanD0958/grimoire/internal/tui/keys"

// keyContext maps the model's tab and focus to the key table that applies.
// It mirrors the dispatch order in onNavKey: the workspace tabs first, then
// the sidebar tab that has its own handler.
func (m *Model) keyContext() keys.Context {
	if m.focus == focusWorkspace {
		switch {
		case m.workspaceTab == tabPlan:
			return keys.Plan
		case m.workspaceTab == tabChanges:
			return keys.Changes
		case m.workspaceTab >= tabContext:
			return keys.Reader
		}
	}
	switch m.sidebarTab {
	case 0:
		return keys.Tickets
	case 1:
		return keys.Sessions
	case 2:
		if m.workspaceTab != tabTerminal {
			return keys.Global // the Workflows handler only runs on the Terminal tab
		}
		if m.focus == focusWorkspace {
			return keys.WorkflowPreview
		}
		return keys.Workflows
	case tabPlugins:
		if m.workspaceTab != tabTerminal {
			return keys.Global
		}
		return keys.Plugins
	case 4:
		return keys.Settings
	}
	return keys.Global
}
