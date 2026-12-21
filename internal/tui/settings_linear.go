package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// openLinearForm opens the Add Linear form, or the rotate-key form for id.
func (m *Model) openLinearForm(rotateID string) tea.Cmd {
	m.modal = modalLinearForm
	m.set.rotate, m.set.err = rotateID, ""
	for i := range m.set.lin {
		m.set.lin[i].SetValue("")
		m.set.lin[i].Blur()
	}
	if rotateID != "" {
		m.set.linFocus = 1
		return m.set.lin[1].Focus()
	}
	if len(m.set.cfg.Linear) == 0 {
		m.set.lin[0].SetValue("personal")
	}
	m.set.linFocus = 0
	return m.set.lin[0].Focus()
}

func (m *Model) onLinearFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "ctrl+o":
		if err := m.opts.Integrations.OpenLinearKeyPage(); err != nil {
			m.set.err = err.Error()
		}
		return m, nil
	case "tab", "down", "shift+tab", "up":
		if m.set.rotate != "" {
			return m, nil
		}
		m.set.lin[m.set.linFocus].Blur()
		m.set.linFocus = 1 - m.set.linFocus
		return m, m.set.lin[m.set.linFocus].Focus()
	case "enter":
		if m.set.linFocus == 0 {
			m.set.lin[0].Blur()
			m.set.linFocus = 1
			return m, m.set.lin[1].Focus()
		}
		id, key := strings.TrimSpace(m.set.lin[0].Value()), strings.TrimSpace(m.set.lin[1].Value())
		integ := m.opts.Integrations
		m.set.err = ""
		if m.set.rotate != "" {
			id := m.set.rotate
			return m, m.integrationCmd("Testing key…", true, func(ctx context.Context) (string, error) {
				acct, err := integ.RotateLinear(ctx, id, key)
				return "Key rotated · " + acct, err
			}, "")
		}
		return m, m.integrationCmd("Testing connection…", true, func(ctx context.Context) (string, error) {
			acct, err := integ.AddLinear(ctx, id, key)
			return "Connected to Linear as " + acct, err
		}, integration.TicketSource("linear", id))
	}
	var cmd tea.Cmd
	m.set.lin[m.set.linFocus], cmd = m.set.lin[m.set.linFocus].Update(msg)
	return m, cmd
}

func (m *Model) onImportLinearKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "y", "enter":
		integ := m.opts.Integrations
		id := "personal"
		m.modal = modalNone
		return m, m.integrationCmd("Importing and testing…", false, func(ctx context.Context) (string, error) {
			acct, err := integ.ImportLegacyLinear(ctx, id)
			return "Imported Linear as linear:" + id + " · " + acct, err
		}, integration.TicketSource("linear", id))
	case "n", "esc":
		m.modal = modalNone
	}
	return m, nil
}

func (m *Model) onSourceKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.set.sources)
	switch k {
	case "esc":
		m.modal = modalNone
	case "j", "down":
		m.set.srcIdx = (m.set.srcIdx + 1) % max(n, 1)
	case "k", "up":
		m.set.srcIdx = (m.set.srcIdx - 1 + n) % max(n, 1)
	case "enter":
		m.modal = modalNone
		if m.set.srcIdx < n {
			return m, m.projectsCmd(m.set.sources[m.set.srcIdx])
		}
	}
	return m, nil
}

func (m *Model) linearFormView() string {
	var b strings.Builder
	if m.set.rotate != "" {
		b.WriteString(theme.Title.Render("Rotate key · linear:"+m.set.rotate) + "\n\n")
		b.WriteString(m.set.lin[1].View() + "\n")
	} else {
		b.WriteString(theme.Title.Render("Add Linear") + "\n\n")
		b.WriteString(m.set.lin[0].View() + "\n" + m.set.lin[1].View() + "\n")
	}
	b.WriteString("\n" + theme.Dim.Render("Create a personal API key in Linear → Settings → Security & access (ctrl+o opens it).") + "\n")
	b.WriteString(theme.Dim.Render("Saved to ~/.grimoire/secrets.yaml (0600) after a successful test.") + "\n")
	if m.set.err != "" {
		b.WriteString("\n" + theme.Bad.Render(m.set.err) + "\n")
	}
	b.WriteString("\n" + m.formHint("tab next · ⏎ next/test & save · esc cancel"))
	return theme.Modal().Width(min(72, m.w-4)).Render(b.String())
}

func (m *Model) importLinearView() string {
	var b strings.Builder
	b.WriteString(theme.Title.Render("Import Linear from old config?") + "\n\n")
	b.WriteString(theme.Text.Render("Found a Linear API key in ~/.grimoire/config.yaml") + theme.Dim.Render(" (••••••••)") + "\n\n")
	b.WriteString(theme.Dim.Render("The key is tested, then saved to secrets.yaml (0600) as linear:personal.\nThe old file is not changed.") + "\n\n")
	b.WriteString(theme.KeyHint.Render("y") + theme.Dim.Render(" import · ") + theme.KeyHint.Render("n") + theme.Dim.Render(" cancel"))
	return theme.Modal().Render(b.String())
}

func (m *Model) sourceView() string {
	var b strings.Builder
	b.WriteString(theme.Title.Render("Ticket source for "+m.env.ID) + "\n\n")
	for i, src := range m.set.sources {
		label := theme.Text.Render(src)
		if src == m.set.binding.Source {
			label += theme.Dim.Render(" (current)")
		}
		b.WriteString(selectRow(i == m.set.srcIdx, label) + "\n")
	}
	b.WriteString("\n" + theme.Dim.Render("↑↓ move · ⏎ choose projects/teams/repository · esc cancel"))
	return theme.Modal().Render(b.String())
}
