package tui

import (
	"context"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

func isGitHubSource(source string) bool { return strings.HasPrefix(source, "github:") }

// openGitHubForm opens the Add GitHub form (an id; gh holds the login).
func (m *Model) openGitHubForm() tea.Cmd {
	m.modal = modalGitHubForm
	m.set.rotate, m.set.err = "", ""
	m.set.gh.SetValue("")
	if len(m.set.cfg.GitHub) == 0 {
		m.set.gh.SetValue("github")
	}
	return m.set.gh.Focus()
}

func (m *Model) onGitHubFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.set.gh.Blur()
		m.modal = modalNone
		return m, nil
	case "enter":
		id := strings.TrimSpace(m.set.gh.Value())
		integ := m.opts.Integrations
		m.set.err = ""
		return m, m.integrationCmd("Checking the gh login…", true, func(ctx context.Context) (string, error) {
			acct, err := integ.AddGitHub(ctx, id)
			return "Connected to GitHub as " + acct, err
		}, integration.TicketSource("github", id))
	}
	var cmd tea.Cmd
	m.set.gh, cmd = m.set.gh.Update(msg)
	return m, cmd
}

func (m *Model) githubFormView() string {
	var b strings.Builder
	b.WriteString(theme.Title.Render("Add GitHub Issues") + "\n\n")
	b.WriteString(m.set.gh.View() + "\n")
	b.WriteString(theme.Dim.Render("A label for this connection (e.g. github or personal), not a URL.") + "\n\n")
	b.WriteString(theme.Text.Render("Open issues assigned to you in this repository's origin") + "\n")
	b.WriteString(theme.Text.Render("will show up in Tickets.") + "\n\n")
	b.WriteString(theme.Dim.Render("Signs in with the GitHub CLI (gh). No token is stored.") + "\n")
	if m.set.err != "" {
		b.WriteString("\n" + theme.Bad.Render(m.set.err) + "\n")
	}
	b.WriteString("\n" + m.formHint("⏎ check & save · esc cancel"))
	return theme.Modal().Width(min(72, m.w-4)).Render(b.String())
}
