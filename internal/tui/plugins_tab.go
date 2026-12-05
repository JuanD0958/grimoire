package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/JuanD0958/grimoire/internal/app/plugins"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/plugin"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Plugins is the subset of the plugins service the TUI uses.
type Plugins interface {
	Last(ctx context.Context, env environment.Environment) (plugin.Analysis, bool, error)
	Analyze(ctx context.Context, env environment.Environment) (plugin.Analysis, error)
	Inspect(ctx context.Context, env environment.Environment, id string) (plugin.Inspection, error)
	InstallCommand(id, scope string) string
	ScopeFile(env environment.Environment, scope string) string
	Install(ctx context.Context, env environment.Environment, a plugins.Approval) (string, error)
}

const tabPlugins = 3 // sidebar index

type installStep int

const (
	instScope installStep = iota
	instShared
	instConfirm
	instRunning
	instDone
)

type pluginState struct {
	loaded    bool
	has       bool
	analysis  plugin.Analysis
	analyzing bool
	err       string
	idx       int
	insp      map[string]plugin.Inspection
	inspErr   map[string]string
	scroll    int

	// install dialog
	step     installStep
	scopeIdx int
	target   plugin.Plugin
	output   string
	instErr  string
}

func newPluginState() pluginState {
	return pluginState{insp: map[string]plugin.Inspection{}, inspErr: map[string]string{}}
}

type pluginsMsg struct {
	envID    string
	analysis plugin.Analysis
	has      bool
	err      error
	analyzed bool
}

type inspectMsg struct {
	id   string
	insp plugin.Inspection
	err  error
}

type installedMsg struct {
	output string
	err    error
}

// pluginRows are the recommendations followed by installed plugins.
func (m *Model) pluginRows() []plugin.Plugin {
	var rows []plugin.Plugin
	for _, r := range m.plug.analysis.Recs {
		rows = append(rows, r.Plugin)
	}
	return append(rows, m.plug.analysis.Installed...)
}

func (m *Model) selectedPlugin() (plugin.Plugin, bool) {
	rows := m.pluginRows()
	if m.plug.idx < len(rows) {
		return rows[m.plug.idx], true
	}
	return plugin.Plugin{}, false
}

func (m *Model) recFor(id string) (plugin.Rec, bool) {
	for _, r := range m.plug.analysis.Recs {
		if r.Plugin.ID == id {
			return r, true
		}
	}
	return plugin.Rec{}, false
}

// pluginsTabCmd loads the cached analysis, analyzing on first visit.
func (m *Model) pluginsTabCmd() tea.Cmd {
	if m.opts.Plugins == nil || !m.hasEnv {
		return nil
	}
	svc, ctx, env := m.opts.Plugins, m.ctx, m.env
	return func() tea.Msg {
		a, ok, err := svc.Last(ctx, env)
		if err == nil && !ok {
			a, err = svc.Analyze(ctx, env)
			return pluginsMsg{envID: env.ID, analysis: a, has: err == nil, err: err, analyzed: true}
		}
		return pluginsMsg{envID: env.ID, analysis: a, has: ok, err: err}
	}
}

func (m *Model) analyzeCmd() tea.Cmd {
	if m.opts.Plugins == nil || !m.hasEnv || m.plug.analyzing {
		return nil
	}
	m.plug.analyzing = true
	svc, ctx, env := m.opts.Plugins, m.ctx, m.env
	return func() tea.Msg {
		a, err := svc.Analyze(ctx, env)
		return pluginsMsg{envID: env.ID, analysis: a, has: err == nil, err: err, analyzed: true}
	}
}

func (m *Model) inspectCmd() tea.Cmd {
	p, ok := m.selectedPlugin()
	if !ok || m.opts.Plugins == nil {
		return nil
	}
	if _, done := m.plug.insp[p.ID]; done {
		return nil
	}
	svc, ctx, env := m.opts.Plugins, m.ctx, m.env
	return func() tea.Msg {
		in, err := svc.Inspect(ctx, env, p.ID)
		return inspectMsg{id: p.ID, insp: in, err: err}
	}
}

func (m *Model) onPluginsMsg(msg pluginsMsg) tea.Cmd {
	if msg.envID != m.env.ID {
		return nil
	}
	m.plug.loaded, m.plug.analyzing = true, false
	m.plug.err = ""
	if msg.err != nil {
		m.plug.err = msg.err.Error()
		return nil
	}
	m.plug.has, m.plug.analysis = msg.has, msg.analysis
	if n := len(m.pluginRows()); m.plug.idx >= n {
		m.plug.idx = max(n-1, 0)
	}
	if msg.analyzed {
		m.setNotice(fmt.Sprintf("Analyzed %s · %d recommendation(s)", m.env.ID, len(msg.analysis.Recs)), false)
	}
	return m.inspectCmd()
}

func (m *Model) onInspectMsg(msg inspectMsg) {
	if msg.err != nil {
		m.plug.inspErr[msg.id] = msg.err.Error()
		return
	}
	m.plug.insp[msg.id] = msg.insp
	delete(m.plug.inspErr, msg.id)
}

// onPluginsKey handles NAV keys on the Plugins tab.
func (m *Model) onPluginsKey(k string) (tea.Model, tea.Cmd, bool) {
	if m.opts.Plugins == nil {
		return m, nil, false
	}
	n := len(m.pluginRows())
	switch k {
	case "j", "down":
		if n > 0 {
			m.plug.idx, m.plug.scroll = (m.plug.idx+1)%n, 0
		}
		return m, m.inspectCmd(), true
	case "k", "up":
		if n > 0 {
			m.plug.idx, m.plug.scroll = (m.plug.idx-1+n)%n, 0
		}
		return m, m.inspectCmd(), true
	case "a":
		return m, m.analyzeCmd(), true
	case "pgdown", "space", "ctrl+d":
		m.plug.scroll += 10
		return m, nil, true
	case "pgup", "ctrl+u":
		m.plug.scroll = max(m.plug.scroll-10, 0)
		return m, nil, true
	case "i", "enter":
		p, ok := m.selectedPlugin()
		if !ok {
			return m, nil, true
		}
		if p.Installed {
			m.setNotice(p.Name+" is already installed ("+p.Scope+" scope)", false)
			return m, nil, true
		}
		if _, ok := m.plug.insp[p.ID]; !ok {
			m.setNotice("Inspecting "+p.Name+" first…", false)
			return m, m.inspectCmd(), true
		}
		m.plug.target, m.plug.step, m.plug.scopeIdx, m.plug.output, m.plug.instErr = p, instScope, 0, "", ""
		m.modal = modalPluginInstall
		return m, nil, true
	}
	return m, nil, false
}

func (m *Model) onInstallKey(k string) (tea.Model, tea.Cmd) {
	p := &m.plug
	scope := plugins.Scopes[p.scopeIdx]
	switch p.step {
	case instScope:
		switch k {
		case "j", "down":
			p.scopeIdx = (p.scopeIdx + 1) % len(plugins.Scopes)
		case "k", "up":
			p.scopeIdx = (p.scopeIdx - 1 + len(plugins.Scopes)) % len(plugins.Scopes)
		case "enter":
			if scope == ports.ScopeProject {
				p.step = instShared
			} else {
				p.step = instConfirm
			}
		case "esc", "q":
			m.modal = modalNone
		}
	case instShared:
		switch k {
		case "y":
			p.step = instConfirm
		case "n", "esc":
			p.step = instScope
		}
	case instConfirm:
		switch k {
		case "y":
			p.step = instRunning
			svc, ctx, env := m.opts.Plugins, m.ctx, m.env
			a := plugins.Approval{ID: p.target.ID, Scope: scope, SharedConfirmed: scope == ports.ScopeProject}
			return m, func() tea.Msg {
				out, err := svc.Install(ctx, env, a)
				return installedMsg{output: out, err: err}
			}
		case "n", "esc":
			p.step = instScope
		}
	case instDone:
		if k == "esc" || k == "enter" || k == "q" {
			m.modal = modalNone
			return m, m.pluginsTabCmd()
		}
	}
	return m, nil
}

func (m *Model) onInstalledMsg(msg installedMsg) {
	m.plug.step, m.plug.output = instDone, msg.output
	if msg.err != nil {
		m.plug.instErr = msg.err.Error()
		return
	}
	m.setNotice(m.plug.target.Name+" installed · start or resume a session to load it", false)
}

// ---------------------------------------------------------------- views

func (m *Model) pluginList(w int) []string {
	if m.opts.Plugins == nil {
		return wrap(theme.Dim.Render("Plugin recommendations are unavailable."), w)
	}
	switch {
	case !m.hasEnv:
		return wrap(theme.Dim.Render("Register a repository first."), w)
	case m.plug.analyzing || !m.plug.loaded:
		return []string{theme.Dim.Render("Analyzing " + m.env.ID + "…")}
	case m.plug.err != "":
		return append(wrap(theme.Bad.Render(m.plug.err), w), "", theme.Dim.Render("a retry"))
	}
	a := m.plug.analysis
	out := []string{theme.Dim.Render("RECOMMENDED · " + ago(a.At))}
	if len(a.Recs) == 0 {
		out = append(out, theme.Dim.Render("Nothing to recommend for this repo."))
	}
	i := 0
	for _, r := range a.Recs {
		out = append(out, selectRow(i == m.plug.idx, theme.Text.Render(r.Plugin.Name)+" "+theme.Dim.Render(r.Plugin.Category)))
		i++
	}
	if len(a.Installed) > 0 {
		out = append(out, "", theme.Dim.Render("INSTALLED"))
		for _, p := range a.Installed {
			label := theme.Good.Render("✓ ") + theme.Text.Render(p.Name) + theme.Dim.Render(" ("+p.Scope+")")
			out = append(out, selectRow(i == m.plug.idx, label))
			i++
		}
	}
	return append(out, "", theme.Dim.Render("a analyze · ⏎/i install · official catalog"))
}

// pluginDetail is the workspace for the Plugins tab: profile, the selected
// plugin's reasons, and its inspection.
func (m *Model) pluginDetail(w, h int) []string {
	a := m.plug.analysis
	var lines []string
	if m.plug.loaded && m.plug.err == "" {
		var sig []string
		for _, s := range a.Profile.Signals {
			sig = append(sig, s.Name)
		}
		lines = append(lines, wrap(theme.Dim.Render("This repo: ")+theme.Text.Render(strings.Join(sig, ", ")), w)...)
		lines = append(lines, theme.Dim.Render(strings.Repeat("─", w)))
	}
	p, ok := m.selectedPlugin()
	if !ok {
		return append(lines, theme.Dim.Render("Select a plugin to see why it's recommended and what it contains."))
	}
	var body []string
	head := theme.Text.Bold(true).Render(p.Name)
	if p.Author != "" {
		head += theme.Dim.Render(" by " + p.Author)
	}
	if p.InstallCount > 0 {
		head += theme.Dim.Render(fmt.Sprintf(" · %d installs", p.InstallCount))
	}
	body = append(body, head)
	body = append(body, wrap(theme.Text.Render(p.Description), w)...)
	if r, ok := m.recFor(p.ID); ok {
		body = append(body, "", theme.Text.Bold(true).Render("Why"))
		for _, why := range r.Reasons {
			body = append(body, wrap("  • "+why, w)...)
		}
	}
	body = append(body, "", theme.Text.Bold(true).Render("Inspection")+theme.Dim.Render(" (read from its files; nothing is run)"))
	body = append(body, m.inspectionLines(p, w)...)
	if off := min(m.plug.scroll, max(len(body)-1, 0)); off > 0 {
		body = body[off:]
	}
	rest := h - len(lines) - 1
	lines = append(lines, fitRows(body, max(rest, 0))...)
	hint := "⏎/i install… · j/k plugin · pgdn scroll · a re-analyze"
	if p.Installed {
		hint = "installed (" + p.Scope + ") · j/k plugin · a re-analyze"
	}
	return append(lines, theme.Info.Render(hint))
}

func (m *Model) inspectionLines(p plugin.Plugin, w int) []string {
	if e, ok := m.plug.inspErr[p.ID]; ok {
		return wrap(theme.Bad.Render(e), w)
	}
	in, ok := m.plug.insp[p.ID]
	if !ok {
		return []string{theme.Dim.Render("Inspecting…")}
	}
	warn := theme.Warning
	var out []string
	out = append(out, kv("Origin", theme.Text.Render(p.Origin)))
	if p.Version != "" {
		out = append(out, kv("Version", p.Version))
	}
	list := func(label string, xs []string) {
		if len(xs) > 0 {
			out = append(out, wrap(kv(label, strings.Join(xs, ", ")), w)...)
		}
	}
	list("Skills", in.Skills)
	list("Commands", in.Commands)
	list("Agents", in.Agents)
	for _, hk := range in.Hooks {
		m := hk.Event
		if hk.Matcher != "" {
			m += "(" + hk.Matcher + ")"
		}
		out = append(out, wrap(kv("Hook", warn.Render(m+" → "+hk.Command)), w)...)
	}
	for _, s := range in.MCP {
		line := s.Kind + " " + s.Target
		if len(s.Env) > 0 {
			line += " · env " + strings.Join(s.Env, ", ")
		}
		out = append(out, wrap(kv("MCP "+s.Name, warn.Render(line)), w)...)
	}
	for _, s := range in.LSP {
		out = append(out, wrap(kv("LSP "+s.Name, theme.Text.Render(s.Target)), w)...)
	}
	if len(in.Skills)+len(in.Commands)+len(in.Agents)+len(in.Hooks)+len(in.MCP)+len(in.LSP) == 0 && in.Complete {
		out = append(out, theme.Dim.Render("No components found."))
	}
	if risks := in.Risks(); len(risks) > 0 {
		out = append(out, "", warn.Render("Risk summary"))
		for _, r := range risks {
			out = append(out, wrap(warn.Render("  ! ")+r, w)...)
		}
	} else {
		out = append(out, "", theme.Good.Render("No hooks, servers or network access: instructions only."))
	}
	return out
}

var scopeHelp = map[string]string{
	ports.ScopeLocal:   "Only you, only this repo (and its worktrees). Not committed.",
	ports.ScopeProject: "Everyone on this repo: a shared, committed settings file.",
	ports.ScopeUser:    "Every repository on this machine.",
}

func (m *Model) installView() string {
	p := m.plug
	t := p.target
	scope := plugins.Scopes[p.scopeIdx]
	var b strings.Builder
	b.WriteString(theme.Title.Render("Install "+t.Name) + theme.Dim.Render("  ("+t.ID+")") + "\n\n")
	switch p.step {
	case instScope:
		b.WriteString(theme.Text.Render("Scope") + "\n")
		for i, s := range plugins.Scopes {
			label := theme.Text.Render(fmt.Sprintf("%-8s", s)) + " " + theme.Dim.Render(scopeHelp[s])
			if s == ports.ScopeUser {
				label = theme.Warning.Render(fmt.Sprintf("%-8s", s)) + " " + theme.Warning.Render(scopeHelp[s])
			}
			if s == ports.ScopeLocal {
				label += theme.Dim.Render(" (default)")
			}
			b.WriteString(selectRow(i == p.scopeIdx, label) + "\n")
		}
		b.WriteString("\n" + theme.Dim.Render("↑↓ scope · ⏎ next · esc cancel"))
	case instShared:
		b.WriteString(theme.Warning.Render("Project scope changes "+m.opts.Plugins.ScopeFile(m.env, ports.ScopeProject)+".") + "\n")
		b.WriteString(theme.Warning.Render("It's a shared, committed file: everyone who pulls it gets this plugin.") + "\n\n")
		b.WriteString(theme.KeyHint.Render("y") + " I understand · " + theme.KeyHint.Render("n") + " back")
	case instConfirm:
		b.WriteString(theme.Text.Render("Grimoire will run, in "+m.env.Path+":") + "\n")
		b.WriteString(theme.Info.Render("  "+m.opts.Plugins.InstallCommand(t.ID, scope)) + "\n")
		b.WriteString(theme.Dim.Render("  changes "+m.opts.Plugins.ScopeFile(m.env, scope)) + "\n\n")
		if in, ok := m.plug.insp[t.ID]; ok {
			for _, r := range in.Risks() {
				b.WriteString(theme.Warning.Render("  ! "+r) + "\n")
			}
		}
		b.WriteString("\n" + theme.Dim.Render("The plugin loads when a session starts or resumes.") + "\n\n")
		b.WriteString(theme.KeyHint.Render("y") + " approve and install · " + theme.KeyHint.Render("n") + " back")
	case instRunning:
		b.WriteString(theme.Info.Render("Installing…"))
	case instDone:
		if p.instErr != "" {
			b.WriteString(theme.Bad.Render(p.instErr) + "\n")
		} else {
			b.WriteString(theme.Good.Render("Installed at "+scope+" scope.") + " " + theme.Dim.Render("Start or resume a session to load it.") + "\n")
		}
		if out := strings.TrimSpace(p.output); out != "" {
			lines := strings.Split(out, "\n")
			if len(lines) > 8 {
				lines = lines[len(lines)-8:]
			}
			b.WriteString("\n" + theme.Dim.Render(strings.Join(lines, "\n")) + "\n")
		}
		b.WriteString("\n" + theme.Dim.Render("⏎ close"))
	}
	return theme.Modal().Width(min(86, m.w-4)).Render(lipgloss.NewStyle().Render(b.String()))
}
