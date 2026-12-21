package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Integrations is the subset of the integrations service the TUI uses.
type Integrations interface {
	List(ctx context.Context) (integration.Config, error)
	AddJira(ctx context.Context, id, site, email, token string) (string, error)
	RotateJira(ctx context.Context, id, token string) (string, error)
	RemoveJira(ctx context.Context, id string) error
	CheckJira(ctx context.Context, id string) (string, error)
	Legacy() (ports.LegacyJira, bool)
	ImportLegacy(ctx context.Context, id string) (string, error)
	OpenTokenPage() error
	AddLinear(ctx context.Context, id, token string) (string, error)
	RotateLinear(ctx context.Context, id, token string) (string, error)
	RemoveLinear(ctx context.Context, id string) error
	CheckLinear(ctx context.Context, id string) (string, error)
	LegacyLinear() bool
	ImportLegacyLinear(ctx context.Context, id string) (string, error)
	OpenLinearKeyPage() error
	AddGitHub(ctx context.Context, id string) (string, error)
	RemoveGitHub(ctx context.Context, id string) error
	CheckGitHub(ctx context.Context, id string) (string, error)
}

// tabSettings is the Settings sidebar index.
const tabSettings = 4

type setRowKind int

const (
	setJira setRowKind = iota
	setAddJira
	setImport
	setLinear
	setAddLinear
	setImportLinear
	setGitHub
	setAddGitHub
	setBinding
)

type setRow struct {
	kind   setRowKind
	jira   integration.Jira
	linear integration.Linear
	github integration.GitHub
}

// source is the row's ticket source ("jira:work"), "" for action rows.
func (r setRow) source() string {
	switch r.kind {
	case setJira:
		return integration.TicketSource("jira", r.jira.ID)
	case setLinear:
		return integration.TicketSource("linear", r.linear.ID)
	case setGitHub:
		return integration.TicketSource("github", r.github.ID)
	}
	return ""
}

type jiraStatus struct {
	account string
	err     string
	checked time.Time // when the check finished
}

type settingsState struct {
	loaded  bool
	cfg     integration.Config
	legacy  ports.LegacyJira
	hasLeg  bool
	legLin  bool // old config has a Linear key
	binding tickets.Binding
	status  map[string]jiraStatus // by ticket source
	idx     int

	// Linear add / rotate form (id, key)
	lin      [2]textinput.Model
	linFocus int

	// GitHub add form (id only: the GitHub CLI holds the login)
	gh textinput.Model

	// source picker (more than one integration)
	sources []string
	srcIdx  int

	// add / rotate form
	inputs [4]textinput.Model // id, site, email, token
	focus  int
	rotate string // integration id when rotating (token field only)
	err    string

	// project picker
	source   string
	projects []ports.TrackerProject
	checked  map[string]bool
	pickIdx  int
	pickErr  string
}

func newSettingsState() settingsState {
	var s settingsState
	labels := []string{"Id     › ", "Site   › ", "Email  › ", "Token  › "}
	for i := range s.inputs {
		s.inputs[i] = textinput.New()
		s.inputs[i].Prompt = labels[i]
	}
	s.inputs[0].Placeholder = "work"
	s.inputs[1].Placeholder = "acme.atlassian.net"
	s.inputs[2].Placeholder = "you@company.com"
	s.inputs[3].Placeholder = "API token"
	s.inputs[3].EchoMode = textinput.EchoPassword
	s.inputs[3].EchoCharacter = '•'
	s.status = map[string]jiraStatus{}
	s.lin[0], s.lin[1] = textinput.New(), textinput.New()
	s.lin[0].Prompt, s.lin[1].Prompt = "Id   › ", "Key  › "
	s.lin[0].Placeholder, s.lin[1].Placeholder = "personal", "lin_api_…"
	s.lin[1].EchoMode, s.lin[1].EchoCharacter = textinput.EchoPassword, '•'
	s.gh = textinput.New()
	s.gh.Prompt, s.gh.Placeholder = "Connection name › ", "github"
	return s
}

func (m *Model) settingsRows() []setRow {
	var rows []setRow
	for _, j := range m.set.cfg.Jira {
		rows = append(rows, setRow{kind: setJira, jira: j})
	}
	rows = append(rows, setRow{kind: setAddJira})
	if m.set.hasLeg && !m.legacyImported() {
		rows = append(rows, setRow{kind: setImport})
	}
	for _, l := range m.set.cfg.Linear {
		rows = append(rows, setRow{kind: setLinear, linear: l})
	}
	rows = append(rows, setRow{kind: setAddLinear})
	if m.set.legLin && len(m.set.cfg.Linear) == 0 {
		rows = append(rows, setRow{kind: setImportLinear})
	}
	for _, g := range m.set.cfg.GitHub {
		rows = append(rows, setRow{kind: setGitHub, github: g})
	}
	rows = append(rows, setRow{kind: setAddGitHub})
	if m.hasEnv {
		rows = append(rows, setRow{kind: setBinding})
	}
	return rows
}

func (m *Model) legacyImported() bool {
	site, err := integration.NormalizeSite(m.set.legacy.Site)
	if err != nil {
		return false
	}
	for _, j := range m.set.cfg.Jira {
		if j.Site == site && strings.EqualFold(j.Email, m.set.legacy.Email) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- messages

type settingsMsg struct {
	cfg     integration.Config
	legacy  ports.LegacyJira
	hasLeg  bool
	legLin  bool
	binding tickets.Binding
	status  map[string]jiraStatus
	err     error
}

type integrationDoneMsg struct {
	notice string
	err    error
	bindTo string // ticket source to offer binding for
}

type projectsMsg struct {
	source   string
	projects []ports.TrackerProject
	err      error
}

type boundMsg struct{ err error }

// autoBoundMsg reports AutoBind for a just-added integration.
type autoBoundMsg struct {
	source string
	bound  bool
	err    error
}

// ---------------------------------------------------------------- commands

func (m *Model) settingsCmd() tea.Cmd {
	if m.opts.Integrations == nil {
		return nil
	}
	integ, tick, ctx, env, hasEnv := m.opts.Integrations, m.opts.Tickets, m.ctx, m.env, m.hasEnv
	return func() tea.Msg {
		cfg, err := integ.List(ctx)
		msg := settingsMsg{cfg: cfg, err: err, status: map[string]jiraStatus{}}
		msg.legacy, msg.hasLeg = integ.Legacy()
		msg.legLin = integ.LegacyLinear()
		if hasEnv && tick != nil {
			msg.binding, _ = tick.Binding(env)
		}
		status := func(source, acct string, err error) {
			st := jiraStatus{account: acct, checked: time.Now()}
			if err != nil {
				st.err = shortErr(err)
			}
			msg.status[source] = st
		}
		for _, j := range cfg.Jira {
			acct, err := integ.CheckJira(ctx, j.ID)
			status(integration.TicketSource("jira", j.ID), acct, err)
		}
		for _, l := range cfg.Linear {
			acct, err := integ.CheckLinear(ctx, l.ID)
			status(integration.TicketSource("linear", l.ID), acct, err)
		}
		for _, g := range cfg.GitHub {
			acct, err := integ.CheckGitHub(ctx, g.ID)
			status(integration.TicketSource("github", g.ID), acct, err)
		}
		return msg
	}
}

// integrationCmd runs an integration action. cancellable is true only for the
// connection tests, which check before they write anything (the service saves
// after a successful test); imports and removals are not cancellable. fn gets
// the action's own context.
func (m *Model) integrationCmd(busy string, cancellable bool, fn func(ctx context.Context) (string, error), bindTo string) tea.Cmd {
	return m.runBusy(busy, cancellable, func(ctx context.Context) tea.Msg {
		notice, err := fn(ctx)
		return integrationDoneMsg{notice: notice, err: err, bindTo: bindTo}
	})
}

func (m *Model) projectsCmd(source string) tea.Cmd {
	tick, env := m.opts.Tickets, m.env
	return m.runBusy("Loading projects…", true, func(ctx context.Context) tea.Msg {
		ps, err := tick.AvailableProjects(ctx, env, source)
		return projectsMsg{source: source, projects: ps, err: err}
	})
}

// autoBindCmd binds the environment when the source's choice is fixed, or
// asks for the project picker otherwise (onAutoBound).
func (m *Model) autoBindCmd(source string) tea.Cmd {
	tick, ctx, env := m.opts.Tickets, m.ctx, m.env
	return func() tea.Msg {
		bound, err := tick.AutoBind(ctx, env, source)
		return autoBoundMsg{source: source, bound: bound, err: err}
	}
}

func (m *Model) onAutoBound(msg autoBoundMsg) tea.Cmd {
	switch {
	case msg.err != nil:
		m.setNotice(shortErr(msg.err), true)
		return nil
	case !msg.bound:
		return m.projectsCmd(msg.source)
	}
	m.setNotice("Tickets now come from "+msg.source, false)
	return tea.Batch(m.settingsCmd(), m.ticketsCmd(true))
}

func (m *Model) bindCmd(source string, projects []string) tea.Cmd {
	tick, env := m.opts.Tickets, m.env
	return func() tea.Msg { return boundMsg{err: tick.Bind(env, source, projects)} }
}

// ---------------------------------------------------------------- update

func (m *Model) onSettingsMsg(msg settingsMsg) {
	m.set.loaded = true
	m.set.cfg, m.set.legacy, m.set.hasLeg, m.set.binding, m.set.status = msg.cfg, msg.legacy, msg.hasLeg, msg.binding, msg.status
	m.set.legLin = msg.legLin
	if msg.err != nil {
		m.setNotice(msg.err.Error(), true)
	}
	if n := len(m.settingsRows()); m.set.idx >= n {
		m.set.idx = max(n-1, 0)
	}
}

func (m *Model) onIntegrationDone(msg integrationDoneMsg) tea.Cmd {
	cancelled := m.endBusy(msg.err)
	if msg.err != nil {
		inForm := m.modal == modalJiraForm || m.modal == modalLinearForm || m.modal == modalGitHubForm
		switch {
		case cancelled:
			m.setCancelled() // nothing was saved; a form stays open to resubmit
			if inForm {
				m.set.err = m.notice // the form covers the status bar
			}
		case inForm:
			m.set.err = shortErr(msg.err)
			return nil
		default:
			m.setNotice(shortErr(msg.err), true)
		}
		if inForm {
			return nil
		}
		return m.settingsCmd()
	}
	m.modal = modalNone
	m.setNotice(msg.notice, false)
	cmds := []tea.Cmd{m.settingsCmd(), m.ticketsCmd(true)}
	if msg.bindTo != "" && m.hasEnv && m.set.binding.Source == "" {
		cmds = append(cmds, m.autoBindCmd(msg.bindTo))
	}
	return tea.Batch(cmds...)
}

func (m *Model) onProjectsMsg(msg projectsMsg) {
	cancelled := m.endBusy(msg.err)
	if msg.err != nil {
		if cancelled {
			m.setCancelled()
		} else {
			m.setNotice(shortErr(msg.err), true)
		}
		return
	}
	sort.Slice(msg.projects, func(i, j int) bool { return msg.projects[i].Key < msg.projects[j].Key })
	m.set.source, m.set.projects, m.set.pickIdx, m.set.pickErr = msg.source, msg.projects, 0, ""
	m.set.checked = map[string]bool{}
	for _, p := range msg.projects {
		m.set.checked[p.Key] = p.Selected
	}
	m.modal = modalProjects
}

// activateSettingsRow handles Enter on the Settings tab.
func (m *Model) activateSettingsRow() tea.Cmd {
	rows := m.settingsRows()
	if m.set.idx >= len(rows) || m.opts.Integrations == nil {
		return nil
	}
	row := rows[m.set.idx]
	switch row.kind {
	case setAddJira:
		return m.openJiraForm("")
	case setImport:
		m.modal = modalImport
	case setAddLinear:
		return m.openLinearForm("")
	case setImportLinear:
		m.modal = modalImportLinear
	case setAddGitHub:
		return m.openGitHubForm()
	case setBinding:
		var sources []string
		for _, r := range rows {
			if src := r.source(); src != "" {
				sources = append(sources, src)
			}
		}
		switch {
		case len(sources) == 0:
			m.setNotice("Add a Jira, Linear or GitHub integration first", true)
			return nil
		case len(sources) == 1:
			return m.projectsCmd(sources[0])
		}
		m.set.sources, m.set.srcIdx = sources, 0
		for i, src := range sources {
			if src == m.set.binding.Source {
				m.set.srcIdx = i
			}
		}
		m.modal = modalSource
	case setJira:
		return m.integrationCmd("Testing "+row.jira.ID+"…", true, func(ctx context.Context) (string, error) {
			acct, err := m.opts.Integrations.CheckJira(ctx, row.jira.ID)
			return "jira:" + row.jira.ID + " OK · " + acct, err
		}, "")
	case setLinear:
		return m.integrationCmd("Testing "+row.linear.ID+"…", true, func(ctx context.Context) (string, error) {
			acct, err := m.opts.Integrations.CheckLinear(ctx, row.linear.ID)
			return "linear:" + row.linear.ID + " OK · " + acct, err
		}, "")
	case setGitHub:
		return m.integrationCmd("Testing "+row.github.ID+"…", true, func(ctx context.Context) (string, error) {
			acct, err := m.opts.Integrations.CheckGitHub(ctx, row.github.ID)
			return "github:" + row.github.ID + " OK · " + acct, err
		}, "")
	}
	return nil
}

func (m *Model) onSettingsKey(k string) (tea.Model, tea.Cmd) {
	rows := m.settingsRows()
	var row setRow
	if m.set.idx < len(rows) {
		row = rows[m.set.idx]
	}
	switch k {
	case "r":
		switch row.kind {
		case setJira:
			return m, m.openJiraForm(row.jira.ID)
		case setLinear:
			return m, m.openLinearForm(row.linear.ID)
		}
	case "d":
		if row.kind == setJira || row.kind == setLinear || row.kind == setGitHub {
			m.modal = modalRemoveJira
		}
	case "t":
		return m, m.activateSettingsRow()
	}
	return m, nil
}

func (m *Model) openJiraForm(rotateID string) tea.Cmd {
	m.modal = modalJiraForm
	m.set.rotate, m.set.err = rotateID, ""
	for i := range m.set.inputs {
		m.set.inputs[i].SetValue("")
		m.set.inputs[i].Blur()
	}
	if rotateID != "" {
		m.set.focus = 3
		return m.set.inputs[3].Focus()
	}
	if len(m.set.cfg.Jira) == 0 {
		m.set.inputs[0].SetValue("work")
	}
	if m.set.hasLeg {
		m.set.inputs[1].SetValue(strings.TrimPrefix(m.set.legacy.Site, "https://"))
		m.set.inputs[2].SetValue(m.set.legacy.Email)
	}
	m.set.focus = 0
	return m.set.inputs[0].Focus()
}

func (m *Model) onJiraFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	first := 0
	if m.set.rotate != "" {
		first = 3
	}
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "ctrl+o":
		if err := m.opts.Integrations.OpenTokenPage(); err != nil {
			m.set.err = err.Error()
		}
		return m, nil
	case "tab", "down", "shift+tab", "up":
		if first == 3 {
			return m, nil
		}
		d := 1
		if msg.String() == "shift+tab" || msg.String() == "up" {
			d = 3
		}
		m.set.inputs[m.set.focus].Blur()
		m.set.focus = (m.set.focus + d) % 4
		return m, m.set.inputs[m.set.focus].Focus()
	case "enter":
		if m.set.focus < 3 {
			m.set.inputs[m.set.focus].Blur()
			m.set.focus++
			return m, m.set.inputs[m.set.focus].Focus()
		}
		v := func(i int) string { return strings.TrimSpace(m.set.inputs[i].Value()) }
		integ := m.opts.Integrations
		m.set.err = ""
		if m.set.rotate != "" {
			id, token := m.set.rotate, v(3)
			return m, m.integrationCmd("Testing token…", true, func(ctx context.Context) (string, error) {
				acct, err := integ.RotateJira(ctx, id, token)
				return "Token rotated · " + acct, err
			}, "")
		}
		id, site, email, token := v(0), v(1), v(2), v(3)
		return m, m.integrationCmd("Testing connection…", true, func(ctx context.Context) (string, error) {
			acct, err := integ.AddJira(ctx, id, site, email, token)
			return "Connected to Jira as " + acct, err
		}, integration.TicketSource("jira", id))
	}
	var cmd tea.Cmd
	m.set.inputs[m.set.focus], cmd = m.set.inputs[m.set.focus].Update(msg)
	return m, cmd
}

func (m *Model) onImportKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "y", "enter":
		integ := m.opts.Integrations
		id := "work"
		if _, taken := m.set.cfg.FindJira(id); taken {
			id = "imported"
		}
		m.modal = modalNone
		return m, m.integrationCmd("Importing and testing…", false, func(ctx context.Context) (string, error) {
			acct, err := integ.ImportLegacy(ctx, id)
			return "Imported Jira as jira:" + id + " · " + acct, err
		}, integration.TicketSource("jira", id))
	case "n", "esc":
		m.modal = modalNone
	}
	return m, nil
}

func (m *Model) onRemoveKey(k string) (tea.Model, tea.Cmd) {
	rows := m.settingsRows()
	switch k {
	case "y":
		if m.set.idx >= len(rows) {
			return m, nil
		}
		row := rows[m.set.idx]
		integ := m.opts.Integrations
		switch row.kind {
		case setJira:
			id := row.jira.ID
			m.modal = modalNone
			return m, m.integrationCmd("Removing…", false, func(ctx context.Context) (string, error) {
				return "Removed jira:" + id + " and its token", integ.RemoveJira(ctx, id)
			}, "")
		case setLinear:
			id := row.linear.ID
			m.modal = modalNone
			return m, m.integrationCmd("Removing…", false, func(ctx context.Context) (string, error) {
				return "Removed linear:" + id + " and its key", integ.RemoveLinear(ctx, id)
			}, "")
		case setGitHub:
			id := row.github.ID
			m.modal = modalNone
			return m, m.integrationCmd("Removing…", false, func(ctx context.Context) (string, error) {
				return "Removed github:" + id, integ.RemoveGitHub(ctx, id)
			}, "")
		}
	case "n", "esc":
		m.modal = modalNone
	}
	return m, nil
}

func (m *Model) onProjectsKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.set.projects)
	switch k {
	case "esc":
		m.modal = modalNone
	case "j", "down":
		if n > 0 {
			m.set.pickIdx = (m.set.pickIdx + 1) % n
		}
	case "k", "up":
		if n > 0 {
			m.set.pickIdx = (m.set.pickIdx - 1 + n) % n
		}
	case "space", " ":
		if n > 0 {
			key := m.set.projects[m.set.pickIdx].Key
			m.set.checked[key] = !m.set.checked[key]
		}
	case "enter":
		var keys []string
		for k, on := range m.set.checked {
			if on {
				keys = append(keys, k)
			}
		}
		if len(keys) == 0 {
			m.set.pickErr = "Select at least one project (space)"
			return m, nil
		}
		m.modal = modalNone
		return m, m.bindCmd(m.set.source, keys)
	}
	return m, nil
}

// ---------------------------------------------------------------- views

func (m *Model) settingsList(w int) []string {
	if m.opts.Integrations == nil {
		return wrap(theme.Dim.Render("Settings: edit ~/.grimoire/config/settings.yaml."), w)
	}
	if !m.set.loaded {
		return []string{theme.Dim.Render("Loading…")}
	}
	out := []string{theme.Dim.Render("INTEGRATIONS")}
	envHeader := false
	for i, r := range m.settingsRows() {
		sel := i == m.set.idx
		switch r.kind {
		case setJira:
			st := m.set.status[r.source()]
			state := theme.Good.Render("✓ " + st.account)
			if st.err != "" {
				state = theme.Bad.Render("✕ " + st.err)
			}
			out = append(out, selectRow(sel, theme.Text.Render("jira:"+r.jira.ID)+" "+theme.Dim.Render(strings.TrimPrefix(r.jira.Site, "https://"))))
			out = append(out, "    "+state)
		case setAddJira:
			out = append(out, selectRow(sel, theme.Info.Render("+ Add Jira")))
		case setImport:
			out = append(out, selectRow(sel, theme.Info.Render("↓ Import Jira from old config")))
		case setLinear:
			st := m.set.status[r.source()]
			state := theme.Good.Render("✓ " + st.account)
			if st.err != "" {
				state = theme.Bad.Render("✕ " + st.err)
			}
			out = append(out, selectRow(sel, theme.Text.Render("linear:"+r.linear.ID)+" "+theme.Dim.Render("api.linear.app")))
			out = append(out, "    "+state)
		case setAddLinear:
			out = append(out, selectRow(sel, theme.Info.Render("+ Add Linear")))
		case setImportLinear:
			out = append(out, selectRow(sel, theme.Info.Render("↓ Import Linear from old config")))
		case setGitHub:
			st := m.set.status[r.source()]
			state := theme.Good.Render("✓ " + st.account)
			if st.err != "" {
				state = theme.Bad.Render("✕ " + st.err)
			}
			out = append(out, selectRow(sel, theme.Text.Render("github:"+r.github.ID)+" "+theme.Dim.Render("gh CLI")))
			out = append(out, "    "+state)
		case setAddGitHub:
			out = append(out, selectRow(sel, theme.Info.Render("+ Add GitHub")))
		case setBinding:
			if !envHeader {
				out = append(out, "", theme.Dim.Render("THIS ENVIRONMENT"))
				envHeader = true
			}
			b := m.set.binding
			label := theme.Warning.Render("not configured")
			if b.Source != "" {
				label = theme.Text.Render(b.Source) + theme.Dim.Render(" · "+strings.Join(b.Projects, ", "))
			}
			out = append(out, selectRow(sel, "Tickets: "+label))
		}
	}
	return out
}

func (m *Model) jiraFormView() string {
	var b strings.Builder
	if m.set.rotate != "" {
		b.WriteString(theme.Title.Render("Rotate token · jira:"+m.set.rotate) + "\n\n")
		b.WriteString(m.set.inputs[3].View() + "\n")
	} else {
		b.WriteString(theme.Title.Render("Add Jira Cloud") + "\n\n")
		for i := range m.set.inputs {
			b.WriteString(m.set.inputs[i].View() + "\n")
		}
	}
	b.WriteString("\n" + theme.Dim.Render("Create a token at id.atlassian.com (ctrl+o opens it).") + "\n")
	b.WriteString(theme.Dim.Render("Saved to ~/.grimoire/secrets.yaml (0600) after a successful test.") + "\n")
	if m.set.err != "" {
		b.WriteString("\n" + theme.Bad.Render(m.set.err) + "\n")
	}
	b.WriteString("\n" + m.formHint("tab next · ⏎ next/test & save · esc cancel"))
	return theme.Modal().Width(min(72, m.w-4)).Render(b.String())
}

func (m *Model) importView() string {
	l := m.set.legacy
	var b strings.Builder
	b.WriteString(theme.Title.Render("Import Jira from old config?") + "\n\n")
	b.WriteString(theme.Text.Render("Found in ~/.grimoire/config.yaml:") + "\n")
	b.WriteString(theme.Dim.Render("  site   ") + l.Site + "\n")
	b.WriteString(theme.Dim.Render("  email  ") + l.Email + "\n")
	b.WriteString(theme.Dim.Render("  token  ") + "••••••••" + "\n\n")
	b.WriteString(theme.Dim.Render("The token is tested, then saved to secrets.yaml (0600).\nThe old file is not changed.") + "\n\n")
	b.WriteString(theme.KeyHint.Render("y") + theme.Dim.Render(" import · ") + theme.KeyHint.Render("n") + theme.Dim.Render(" cancel"))
	return theme.Modal().Render(b.String())
}

func (m *Model) removeView() string {
	rows := m.settingsRows()
	src, what := "", "Deletes the integration and its token from secrets.yaml."
	if m.set.idx < len(rows) {
		src = rows[m.set.idx].source()
		if rows[m.set.idx].kind == setGitHub {
			what = "Deletes the integration. Nothing is stored for it in secrets.yaml,\nand the gh login is left as it is."
		}
	}
	return theme.Modal().Render(theme.Title.Render("Remove "+src+"?") + "\n\n" +
		theme.Dim.Render(what) + "\n\n" +
		theme.KeyHint.Render("y") + theme.Dim.Render(" remove · ") + theme.KeyHint.Render("n") + theme.Dim.Render(" cancel"))
}

func (m *Model) projectsView() string {
	var b strings.Builder
	title := "Projects for "
	switch {
	case strings.HasPrefix(m.set.source, "linear:"):
		title = "Teams for "
	case isGitHubSource(m.set.source):
		title = "Repository for "
	}
	b.WriteString(theme.Title.Render(title+m.env.ID) + theme.Dim.Render("  ("+m.set.source+")") + "\n\n")
	maxRows := max(m.h-14, 5)
	start := max(0, m.set.pickIdx-maxRows+1)
	for i := start; i < len(m.set.projects) && i < start+maxRows; i++ {
		p := m.set.projects[i]
		box := "[ ]"
		if m.set.checked[p.Key] {
			box = theme.Good.Render("[x]")
		}
		b.WriteString(selectRow(i == m.set.pickIdx, fmt.Sprintf("%s %-10s %s", box, p.Key, theme.Dim.Render(p.Name))) + "\n")
	}
	if len(m.set.projects) == 0 {
		b.WriteString(theme.Dim.Render("No projects visible to this account.") + "\n")
	}
	if m.set.pickErr != "" {
		b.WriteString("\n" + theme.Bad.Render(m.set.pickErr) + "\n")
	}
	b.WriteString("\n" + theme.Dim.Render("space toggle · ⏎ save to project.yaml · esc cancel"))
	return theme.Modal().Width(min(72, m.w-4)).Render(b.String())
}
