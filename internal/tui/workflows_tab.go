package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

type wfTabState struct {
	updates   map[string]ports.BuiltinStatus // built-ins that differ from this release
	updID     string                         // update being confirmed
	announced bool
	list      []workflows.Summary
	loaded    bool
	idx       int
	eff       workflow.Effective
	effErr    string
	effID     string
	stageIdx  int
	scroll    int
	selectID  string // workflow to select when the next list arrives (after o)
}

type wfListMsg struct {
	list    []workflows.Summary
	updates []ports.BuiltinStatus
	err     error
}

// wfOverrideMsg is the result of o: the created file, or why it wasn't.
type wfOverrideMsg struct {
	id, path string
	err      error
}

type wfEffMsg struct {
	id  string
	eff workflow.Effective
	err error
}

func (m *Model) wfListCmd() tea.Cmd {
	if m.opts.Workflows == nil || !m.hasEnv {
		return nil
	}
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		l, err := wf.List(ctx, env)
		u, _ := wf.BuiltinUpdates(ctx)
		return wfListMsg{list: l, updates: u, err: err}
	}
}

func (m *Model) wfEffCmd() tea.Cmd {
	if m.wft.idx >= len(m.wft.list) {
		return nil
	}
	id := m.wft.list[m.wft.idx].ID
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		e, err := wf.Resolve(ctx, env, id)
		return wfEffMsg{id: id, eff: e, err: err}
	}
}

func (m *Model) onWfList(msg wfListMsg) tea.Cmd {
	m.wft.loaded = true
	m.wft.list = msg.list
	m.wft.updates = map[string]ports.BuiltinStatus{}
	for _, u := range msg.updates {
		m.wft.updates[u.ID] = u
	}
	if len(msg.updates) > 0 && !m.wft.announced {
		m.wft.announced = true
		m.setNotice(fmt.Sprintf("%d built-in workflow update(s) · Workflows tab (3) · U update", len(msg.updates)), false)
	}
	if msg.err != nil {
		m.setNotice(msg.err.Error(), true)
	}
	// After o: stay on the overridden workflow. The id is consumed by the first
	// list that arrives; the selection is index-based and the list order is
	// stable, so an older in-flight list landing first selects the same row.
	if id := m.wft.selectID; id != "" {
		m.wft.selectID = ""
		for i, s := range m.wft.list {
			if s.ID == id {
				m.wft.idx, m.wft.stageIdx, m.wft.scroll = i, 0, 0
				break
			}
		}
	}
	if m.wft.idx >= m.rowCount() {
		m.wft.idx = 0
	}
	return m.wfEffCmd()
}

// rowCount is the number of selectable rows: the workflows, plus the shared
// protocols while their update is pending.
func (m *Model) rowCount() int {
	n := len(m.wft.list)
	if _, ok := m.wft.updates[workflowProtocols]; ok {
		n++
	}
	return n
}

// onProtocolsRow reports whether the shared-protocols row is selected.
func (m *Model) onProtocolsRow() bool {
	_, ok := m.wft.updates[workflowProtocols]
	return ok && m.wft.idx == len(m.wft.list)
}

// onWfOverride reports the scaffolded override and reloads the list, keeping
// the selection on the overridden workflow. On failure nothing is reloaded.
func (m *Model) onWfOverride(msg wfOverrideMsg) tea.Cmd {
	if msg.err != nil {
		m.setNotice(msg.err.Error(), true)
		return nil
	}
	m.setNotice("Created "+msg.path, false)
	list := m.wfListCmd()
	if list != nil { // without a list request nothing would consume the id
		m.wft.selectID = msg.id
	}
	return tea.Batch(list, m.planTabCmd())
}

func (m *Model) onWfEff(msg wfEffMsg) {
	m.wft.effID, m.wft.eff, m.wft.effErr = msg.id, msg.eff, ""
	if msg.err != nil {
		m.wft.effErr = msg.err.Error()
	}
	if m.wft.stageIdx >= len(msg.eff.Stages) {
		m.wft.stageIdx = 0
	}
}

// onWorkflowsKey handles keys on the Workflows tab: j/k pick a workflow (or a
// stage when the workspace has focus), o scaffolds a repo override.
func (m *Model) onWorkflowsKey(k string) (tea.Model, tea.Cmd, bool) {
	if m.opts.Workflows == nil {
		return m, nil, false
	}
	if m.focus == focusWorkspace {
		n := len(m.wft.eff.Stages)
		switch k {
		case "j", "down":
			if n > 0 {
				m.wft.stageIdx, m.wft.scroll = (m.wft.stageIdx+1)%n, 0
			}
			return m, nil, true
		case "k", "up":
			if n > 0 {
				m.wft.stageIdx, m.wft.scroll = (m.wft.stageIdx-1+n)%n, 0
			}
			return m, nil, true
		case "pgdown", "space", "ctrl+d":
			m.wft.scroll += 10
			return m, nil, true
		case "pgup", "ctrl+u":
			m.wft.scroll = max(0, m.wft.scroll-10)
			return m, nil, true
		}
	}
	n := len(m.wft.list)
	if (k == "n" || k == "e") && (m.opts.Creator == nil || m.focus == focusWorkspace || !m.hasEnv) {
		return m, nil, false // keep the global meaning of the key
	}
	if k == "a" && (m.opts.Auditor == nil || m.focus == focusWorkspace || !m.hasEnv) {
		return m, nil, false
	}
	switch k {
	case "a":
		return m.onAuditKey()
	case "n":
		return m, m.startCreatorCmd(workflow.CreatorRequest{Mode: workflow.CreatorCreate}), true
	case "e":
		if m.onProtocolsRow() {
			m.setNotice("shared protocols are updated with U, not edited", true)
			return m, nil, true
		}
		if n == 0 || m.wft.idx >= n {
			return m, nil, true
		}
		s := m.wft.list[m.wft.idx]
		if ok, why := s.Editable(); !ok {
			m.setNotice(why, true)
			return m, nil, true
		}
		return m, m.startCreatorCmd(workflow.CreatorRequest{Mode: workflow.CreatorEdit, Workflow: s.ID}), true
	case "j", "down":
		if rows := m.rowCount(); rows > 0 {
			m.wft.idx, m.wft.stageIdx = (m.wft.idx+1)%rows, 0
			return m, m.wfEffCmd(), true
		}
	case "k", "up":
		if rows := m.rowCount(); rows > 0 {
			m.wft.idx, m.wft.stageIdx = (m.wft.idx-1+rows)%rows, 0
			return m, m.wfEffCmd(), true
		}
	case "enter":
		if m.onProtocolsRow() {
			return m, nil, true // no stages to inspect
		}
		m.focus = focusWorkspace
		return m, nil, true
	case "U":
		// U opens an update only for the selected row's own update: a
		// workflow with one, or the shared protocols row.
		id := ""
		switch {
		case m.onProtocolsRow():
			id = workflowProtocols
		case m.wft.idx < n:
			id = m.wft.list[m.wft.idx].ID
		}
		if _, ok := m.wft.updates[id]; !ok || id == "" {
			m.setNotice("No built-in update for this workflow", false)
			return m, nil, true
		}
		m.wft.updID = id
		m.modal = modalBuiltinUpdate
		return m, nil, true
	case "o":
		if m.onProtocolsRow() {
			return m, nil, true // the shared protocols have no override
		}
		if m.wft.idx < n {
			s := m.wft.list[m.wft.idx]
			if s.Source == workflow.Protected {
				m.setNotice(s.ID+" is a protected built-in: it can't be overridden or copied", true)
				return m, nil, true
			}
			if s.Source == workflow.Local {
				m.setNotice(s.ID+" already has a local definition", true)
				return m, nil, true
			}
			wf, ctx, env := m.opts.Workflows, m.ctx, m.env
			return m, func() tea.Msg {
				p, err := wf.ScaffoldOverride(ctx, env, s.ID)
				return wfOverrideMsg{id: s.ID, path: p, err: err}
			}, true
		}
	}
	return m, nil, false
}

func (m *Model) workflowList(w int) []string {
	if m.opts.Workflows == nil {
		return nil
	}
	if !m.wft.loaded {
		return []string{theme.Dim.Render("Loading…")}
	}
	var out []string
	for i, s := range m.wft.list {
		tag := theme.Dim.Render("global")
		switch {
		case s.Source == workflow.Protected:
			tag = theme.Info.Render("built-in · protected")
		case s.Overridden:
			tag = theme.Info.Render("override")
		case s.Source == workflow.Local:
			tag = theme.Info.Render("local")
		}
		name := s.ID
		if s.Default {
			name += theme.Dim.Render(" (default)")
		}
		if s.Custom {
			tag += " " + theme.Info.Render("custom")
		}
		if u, ok := m.wft.updates[s.ID]; ok {
			tag += " " + updateTag(u)
		}
		if s.Audit != nil {
			tag += " " + auditTag(s.Audit)
		}
		out = append(out, selectRow(i == m.wft.idx, theme.Text.Render(name)+" "+tag))
		if s.Notice != "" {
			for _, l := range wrap(theme.Warning.Render(s.Notice), max(w-2, 1)) {
				out = append(out, "  "+l)
			}
		}
		if s.Err != nil {
			out = append(out, "  "+theme.Bad.Render("invalid: "+s.Err.Error()))
		}
	}
	for _, s := range m.wft.list { // the list is sorted by id
		if s.Custom && s.BuiltinClash {
			out = append(out, wrap(theme.Warning.Render(fmt.Sprintf("a built-in named %s exists but your custom workflow takes precedence; rename yours to receive it", s.ID)), w)...)
		}
	}
	if u, ok := m.wft.updates[workflowProtocols]; ok {
		out = append(out, selectRow(m.onProtocolsRow(), theme.Text.Render("shared protocols")+" "+updateTag(u)))
	}
	return append(append(out, ""), wrap(theme.Dim.Render(m.workflowHint()), max(w, 1))...)
}

// workflowHint is the hint line under the list. It offers only the keys that
// work on the selected row: o on a global workflow, U where the row has an
// update, e on a custom workflow.
func (m *Model) workflowHint() string {
	var hint string
	switch {
	case m.onProtocolsRow():
		hint = "U update shared protocols"
	case m.wft.idx < len(m.wft.list):
		s := m.wft.list[m.wft.idx]
		hint = "⏎ inspect"
		switch s.Source {
		case workflow.Protected:
			hint += " · protected (read-only)"
		case workflow.Local:
			// A repo definition exists: o has nothing left to do.
		default:
			hint += " · o override for this repo"
		}
		if _, ok := m.wft.updates[s.ID]; ok {
			hint += " · U update"
		}
		if ok, _ := s.Auditable(); ok && m.opts.Auditor != nil {
			hint += " · a audit"
		}
	default:
		hint = "⏎ inspect"
	}
	if m.opts.Creator != nil {
		hint += " · n new workflow"
		if !m.onProtocolsRow() && m.wft.idx < len(m.wft.list) && editable(m.wft.list[m.wft.idx]) {
			hint += " · e edit"
		}
	}
	return hint
}

// workflowProtocols is the shared protocols folder (updated like a built-in).
const workflowProtocols = "_protocols"

func updateTag(u ports.BuiltinStatus) string {
	if u.State == ports.BuiltinModified {
		return theme.Warning.Render("update · edited")
	}
	return theme.Info.Render("update")
}

type builtinUpdatedMsg struct {
	id, backup string
	err        error
}

func (m *Model) onBuiltinUpdateKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "y":
		id := m.wft.updID
		m.modal = modalNone
		wf := m.opts.Workflows
		return m, m.runBusy("Updating "+id+"…", false, func(ctx context.Context) tea.Msg {
			b, err := wf.UpdateBuiltin(ctx, id)
			return builtinUpdatedMsg{id: id, backup: b, err: err}
		})
	case "n", "esc":
		m.modal = modalNone
	}
	return m, nil
}

func (m *Model) onBuiltinUpdated(msg builtinUpdatedMsg) tea.Cmd {
	m.endBusy(nil)
	if msg.err != nil {
		m.setNotice(msg.err.Error(), true)
		return nil
	}
	m.setNotice("Updated "+msg.id+" · old copy in "+msg.backup+" · tasks show \"workflow changed · A adopt\"", false)
	return tea.Batch(m.wfListCmd(), m.wfEffCmd(), m.planTabCmd())
}

func (m *Model) builtinUpdateView() string {
	u := m.wft.updates[m.wft.updID]
	var b strings.Builder
	b.WriteString(theme.Title.Render("Update built-in "+u.ID+"?") + "\n\n")
	if u.State == ports.BuiltinModified {
		b.WriteString(theme.Warning.Render("Your copy has local edits. They'll be moved to a backup folder, not merged.") + "\n")
		b.WriteString(theme.Dim.Render("For repo-specific changes, prefer an override (o) after updating.") + "\n\n")
	} else {
		b.WriteString(theme.Text.Render("Your copy is an unmodified older release.") + "\n\n")
	}
	b.WriteString(theme.Dim.Render("Changed files:") + "\n")
	for i, f := range u.Changed {
		if i == 12 {
			b.WriteString(theme.Dim.Render(fmt.Sprintf("  … %d more", len(u.Changed)-12)) + "\n")
			break
		}
		b.WriteString("  " + f + "\n")
	}
	b.WriteString("\n" + theme.Dim.Render("The old folder is kept in ~/.grimoire/workflows/.backup/. Running sessions pick up\nnew skills when resumed; tasks adopt the new version with A in the Plan tab.") + "\n\n")
	b.WriteString(theme.KeyHint.Render("y") + " update · " + theme.KeyHint.Render("n") + " cancel")
	return theme.Modal().Width(min(80, m.w-4)).Render(b.String())
}

// workflowExplain is the Effective workflow view: stages with provenance and
// the generated SKILL.md of the selected stage.
func (m *Model) workflowExplain(w, h int) []string {
	if m.onProtocolsRow() {
		return m.protocolsDetail(w, h)
	}
	if m.wft.effErr != "" {
		return wrap(theme.Bad.Render(m.wft.effErr), w)
	}
	e := m.wft.eff
	if e.ID == "" {
		return []string{theme.Dim.Render("Select a workflow.")}
	}
	var lines []string
	head := theme.Text.Bold(true).Render(e.Name) + theme.Dim.Render(fmt.Sprintf(" · %s · %s", e.ID, e.Source))
	if e.Extends != "" {
		head += theme.Dim.Render(" extends " + e.Extends)
	}
	lines = append(lines, head, theme.Dim.Render(e.Description))
	if m.wft.idx < len(m.wft.list) {
		if s := m.wft.list[m.wft.idx]; s.ID == m.wft.effID && s.Overridden && s.OverridePath != "" {
			lines = append(lines, wrap(theme.Info.Render("override: "+s.OverridePath), w)...)
		}
		if s := m.wft.list[m.wft.idx]; s.ID == m.wft.effID {
			lines = append(lines, auditLines(s, w, m.opts.Auditor != nil)...)
		}
	}
	for i, s := range e.Stages {
		prov := func(f string) string {
			if e.Provenance[s.ID+"."+f] == workflow.Local {
				return theme.Info.Render(f)
			}
			return ""
		}
		var local []string
		for _, f := range []string{"name", "approval", "optional", "depends_on", "inputs", "outputs", "model", "instructions"} {
			if p := prov(f); p != "" {
				local = append(local, p)
			}
		}
		src := theme.Dim.Render("[" + string(e.Provenance[s.ID]) + "]")
		extra := ""
		if len(local) > 0 && e.Provenance[s.ID] != workflow.Local {
			extra = theme.Dim.Render(" local: ") + strings.Join(local, ",")
		}
		appr := ""
		if s.Approval == workflow.ApprovalAfter {
			appr = theme.Warning.Render(" approval")
		}
		mdl := ""
		if s.Model != "" {
			mdl = theme.Dim.Render(" model " + s.Model)
		}
		lines = append(lines, selectRow(i == m.wft.stageIdx && m.focus == focusWorkspace,
			fmt.Sprintf("%-15s %s %s%s%s%s", s.Name, theme.Dim.Render("/grimoire:"+s.Skill), src, appr, mdl, extra)))
	}
	lines = append(lines, theme.Dim.Render(strings.Repeat("─", w)))
	rest := h - len(lines) - 1
	var preview []string
	if m.wft.stageIdx < len(e.Stages) && m.opts.SkillPreview != nil {
		preview = strings.Split(m.opts.SkillPreview(e, e.Stages[m.wft.stageIdx]), "\n")
		for i, l := range preview {
			preview[i] = theme.Dim.Render(l)
		}
		if m.wft.scroll > 0 && m.wft.scroll < len(preview) {
			preview = preview[m.wft.scroll:]
		}
	}
	lines = append(lines, fitRows(preview, max(rest, 0))...)
	hint := "⏎/tab focus stages · j/k stage · pgdn scroll SKILL.md"
	// The keys act on the selected row; the effective view may still show the
	// previous one for a frame.
	src := e.Source
	if m.wft.idx < len(m.wft.list) {
		src = m.wft.list[m.wft.idx].Source
	}
	switch src {
	case workflow.Protected:
		hint += " · read-only"
	case workflow.Local: // the repo already defines it: o has nothing left to do
	default:
		hint += " · o override"
	}
	return append(lines, theme.Info.Render(hint))
}

// protocolsDetail is the right pane of the shared-protocols row: what the
// pending update changes.
func (m *Model) protocolsDetail(w, h int) []string {
	u := m.wft.updates[workflowProtocols]
	lines := []string{
		theme.Text.Bold(true).Render("Shared protocols") + theme.Dim.Render(" · "+workflowProtocols+" · built-in"),
		theme.Dim.Render("Instructions shared by every workflow, updated like a built-in."),
		"",
	}
	if u.State == ports.BuiltinModified {
		lines = append(lines, wrap(theme.Warning.Render("Your copy has local edits. U moves them to a backup folder, it does not merge them."), w)...)
	} else {
		lines = append(lines, theme.Text.Render("Your copy is an unmodified older release."))
	}
	lines = append(lines, "", theme.Dim.Render("Changed files:"))
	for i, f := range u.Changed {
		if len(lines) >= h-2 {
			lines = append(lines, theme.Dim.Render(fmt.Sprintf("  … %d more", len(u.Changed)-i)))
			break
		}
		lines = append(lines, "  "+f)
	}
	return append(lines, "", theme.Info.Render("U update shared protocols"))
}

func editable(s workflows.Summary) bool {
	ok, _ := s.Editable()
	return ok
}
