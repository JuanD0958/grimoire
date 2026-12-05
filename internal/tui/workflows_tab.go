package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

type wfTabState struct {
	list     []workflows.Summary
	loaded   bool
	idx      int
	eff      workflow.Effective
	effErr   string
	effID    string
	stageIdx int
	scroll   int
}

type wfListMsg struct {
	list []workflows.Summary
	err  error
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
		return wfListMsg{list: l, err: err}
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
	if msg.err != nil {
		m.setNotice(msg.err.Error(), true)
	}
	if m.wft.idx >= len(m.wft.list) {
		m.wft.idx = 0
	}
	return m.wfEffCmd()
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
	switch k {
	case "j", "down":
		if n > 0 {
			m.wft.idx, m.wft.stageIdx = (m.wft.idx+1)%n, 0
			return m, m.wfEffCmd(), true
		}
	case "k", "up":
		if n > 0 {
			m.wft.idx, m.wft.stageIdx = (m.wft.idx-1+n)%n, 0
			return m, m.wfEffCmd(), true
		}
	case "enter":
		m.focus = focusWorkspace
		return m, nil, true
	case "o":
		if m.wft.idx < n {
			s := m.wft.list[m.wft.idx]
			if s.Source == workflow.Local {
				m.setNotice(s.ID+" already has a local definition", true)
				return m, nil, true
			}
			wf, ctx, env := m.opts.Workflows, m.ctx, m.env
			return m, func() tea.Msg {
				p, err := wf.ScaffoldOverride(ctx, env, s.ID)
				if err != nil {
					return wfActionMsg{err: err}
				}
				return wfActionMsg{notice: "Created " + p + " · edit it, then reopen this tab"}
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
		case s.Overridden:
			tag = theme.Info.Render("override")
		case s.Source == workflow.Local:
			tag = theme.Info.Render("local")
		}
		name := s.ID
		if s.Default {
			name += theme.Dim.Render(" (default)")
		}
		out = append(out, selectRow(i == m.wft.idx, theme.Text.Render(name)+" "+tag))
		if s.Err != nil {
			out = append(out, "  "+theme.Bad.Render("invalid: "+s.Err.Error()))
		}
	}
	return append(out, "", theme.Dim.Render("⏎ inspect · o override for this repo"))
}

// workflowExplain is the Effective workflow view: stages with provenance and
// the generated SKILL.md of the selected stage.
func (m *Model) workflowExplain(w, h int) []string {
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
	for i, s := range e.Stages {
		prov := func(f string) string {
			if e.Provenance[s.ID+"."+f] == workflow.Local {
				return theme.Info.Render(f)
			}
			return ""
		}
		var local []string
		for _, f := range []string{"name", "approval", "optional", "depends_on", "inputs", "outputs", "instructions"} {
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
		lines = append(lines, selectRow(i == m.wft.stageIdx && m.focus == focusWorkspace,
			fmt.Sprintf("%-15s %s %s%s%s", s.Name, theme.Dim.Render("/grimoire:"+s.Skill), src, appr, extra)))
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
	hint := "⏎/tab focus stages · j/k stage · pgdn scroll SKILL.md · o override"
	return append(lines, theme.Info.Render(hint))
}
