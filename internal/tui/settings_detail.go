package tui

import (
	"fmt"
	"strings"

	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// settingsDetail is the workspace for the Settings tab: what the selected row
// is, how it is doing, and the keys that act on it. It only reads model state.
func (m *Model) settingsDetail(w, h int) []string {
	if m.opts.Integrations == nil || !m.set.loaded {
		return nil
	}
	rows := m.settingsRows()
	if m.set.idx >= len(rows) {
		return nil
	}
	r := rows[m.set.idx]
	var body []string
	switch r.kind {
	case setJira, setLinear, setGitHub:
		body = m.integrationDetail(r, w)
	case setBinding:
		body = m.bindingDetail(rows, w)
	default:
		body = m.actionDetail(r, w)
	}
	return fitRows(body, h)
}

// keyLine is one "key  what it does" row of the keys block.
func keyLine(key, what string) string {
	return theme.KeyHint.Render(fmt.Sprintf("%-8s", key)) + theme.Text.Render(what)
}

func (m *Model) integrationDetail(r setRow, w int) []string {
	var typ, endpoint, remedy string
	keys := []string{keyLine("⏎ / t", "test the connection")}
	switch r.kind {
	case setJira:
		typ, endpoint = "Jira", strings.TrimPrefix(r.jira.Site, "https://")
		remedy = "Press r to rotate the token, or t to test again."
		keys = append(keys, keyLine("r", "rotate the token"))
	case setLinear:
		typ, endpoint = "Linear", "api.linear.app"
		remedy = "Press r to rotate the key, or t to test again."
		keys = append(keys, keyLine("r", "rotate the key"))
	case setGitHub:
		typ, endpoint = "GitHub", "GitHub CLI (gh) · no token is stored"
		remedy = "Fix the problem above (install `gh` or run `gh auth login`), then press t."
	}
	keys = append(keys, keyLine("d", "remove the integration"))

	src := r.source()
	st, checked := m.set.status[src]
	out := []string{theme.Text.Bold(true).Render(src), ""}
	out = append(out, wrap(kv("Type", theme.Text.Render(typ)), w)...)
	out = append(out, wrap(kv("Endpoint", theme.Text.Render(endpoint)), w)...)
	if !checked {
		out = append(out, kv("Last check", theme.Warning.Render("never checked")))
	} else {
		if st.err == "" {
			out = append(out, wrap(kv("Account", theme.Good.Render(st.account)), w)...)
		}
		out = append(out, kv("Last check", theme.Text.Render(ago(st.checked))))
	}
	// Keys come before the error so a short terminal clips the long text, not the keys.
	out = append(out, "", theme.Text.Bold(true).Render("Keys"))
	out = append(out, keys...)
	if checked && st.err != "" {
		out = append(out, "", theme.Bad.Bold(true).Render("✕ Last check failed"))
		out = append(out, wrap(theme.Bad.Render(st.err), w)...)
		out = append(out, "", theme.Text.Bold(true).Render("What to do"))
		out = append(out, wrap(theme.Text.Render(remedy), w)...)
	}
	return out
}

func (m *Model) bindingDetail(rows []setRow, w int) []string {
	b := m.set.binding
	out := []string{theme.Text.Bold(true).Render("Tickets for " + m.env.ID), ""}
	if b.Source == "" {
		out = append(out, kv("Source", theme.Warning.Render("not configured")))
	} else {
		out = append(out, wrap(kv("Source", theme.Text.Render(b.Source)), w)...)
		if len(b.Projects) > 0 {
			out = append(out, wrap(kv("Projects", theme.Text.Render(strings.Join(b.Projects, ", "))), w)...)
		}
	}
	out = append(out, "")
	for _, r := range rows {
		if r.source() != "" {
			out = append(out, wrap(theme.Text.Render("The source and projects decide which tickets the Tickets tab shows for this environment."), w)...)
			out = append(out, "", theme.Text.Bold(true).Render("Keys"), keyLine("⏎", "to choose the source and projects"))
			return out
		}
	}
	return append(out, wrap(theme.Warning.Render("Add an integration first."), w)...)
}

// actionDetail covers the Add and Import rows.
func (m *Model) actionDetail(r setRow, w int) []string {
	var title, text, action string
	switch r.kind {
	case setAddJira:
		title, action = "Add Jira", "open the add form"
		text = "Needs an id for this connection, your site (for example acme.atlassian.net), your account email and an API token from id.atlassian.com."
	case setAddLinear:
		title, action = "Add Linear", "open the add form"
		text = "Needs an id for this connection and a personal API key from your Linear account settings."
	case setAddGitHub:
		title, action = "Add GitHub", "open the add form"
		text = "Needs only a connection name. It signs in with the GitHub CLI (run `gh auth login` first if you have not), and no token is stored."
	case setImport:
		title, action = "Import Jira from the old config", "import it"
		text = "Copies the Jira connection from the old config (" + strings.TrimPrefix(m.set.legacy.Site, "https://") + ", " + m.set.legacy.Email + ") and tests its token before saving. The old file is not changed."
	case setImportLinear:
		title, action = "Import Linear from the old config", "import it"
		text = "Copies the Linear API key from the old config and tests it before saving. The old file is not changed."
	}
	out := []string{theme.Text.Bold(true).Render(title), ""}
	out = append(out, wrap(theme.Text.Render(text), w)...)
	return append(out, "", theme.Text.Bold(true).Render("Keys"), keyLine("⏎", action))
}
