package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Auditor starts workflow-auditor sessions (the auditor service): it creates
// the ticketless task and stages its files; the session is opened here.
type Auditor interface {
	Start(ctx context.Context, env environment.Environment, id string) (task.Task, error)
}

// startAuditorCmd creates the audit task and opens its session (I/O in a Cmd).
func (m *Model) startAuditorCmd(id string) tea.Cmd {
	au, sess, env := m.opts.Auditor, m.opts.Sessions, m.env
	return m.runBusy("Starting the workflow audit…", false, func(ctx context.Context) tea.Msg {
		tk, err := au.Start(ctx, env, id)
		if err != nil {
			return openedMsg{err: err}
		}
		sid, err := sess.StartNew(ctx, env, tk)
		return openedMsg{id: sid, err: err}
	})
}

// onAuditKey handles the audit key on the Workflows tab.
func (m *Model) onAuditKey() (tea.Model, tea.Cmd, bool) {
	if m.onProtocolsRow() {
		m.setNotice("shared protocols are audited together with the workflows that use them", true)
		return m, nil, true
	}
	n := len(m.wft.list)
	if n == 0 || m.wft.idx >= n {
		return m, nil, true
	}
	s := m.wft.list[m.wft.idx]
	if ok, why := s.Auditable(); !ok {
		m.setNotice(why, true)
		return m, nil, true
	}
	return m, m.startAuditorCmd(s.ID), true
}

// auditTag is the row tag of an audited workflow.
func auditTag(a *workflows.AuditStatus) string {
	tag := theme.Info.Render(fmt.Sprintf("audited %d · %s", a.Total, a.Band))
	if a.Due {
		tag += " " + theme.Warning.Render("re-audit due")
	}
	return tag
}

// auditLines is the audit section of a workflow's detail pane: nil for rows
// that are not audited at all (protected, repository workflows, invalid ones).
func auditLines(s workflows.Summary, w int, canAudit bool) []string {
	if ok, _ := s.Auditable(); !ok {
		return nil
	}
	a := s.Audit
	if a == nil && !canAudit {
		return nil // no audit feature wired: say nothing about it
	}
	if a == nil {
		return wrap(theme.Dim.Render("never audited · a audits it against the rubric"), w)
	}
	date := a.Date
	if len(date) >= 10 {
		date = date[:10]
	}
	model := a.Model
	if model == "" {
		model = "unknown"
	}
	out := wrap(theme.Text.Render(fmt.Sprintf("audit %d · %s", a.Total, a.Band))+theme.Dim.Render(fmt.Sprintf(" · %s · rubric v%d · model %s", date, a.RubricVersion, model)), w)
	var dims []string
	for _, d := range a.Dimensions {
		dims = append(dims, d.ID+" "+d.Band)
	}
	out = append(out, wrap(theme.Dim.Render(strings.Join(dims, " · ")), w)...)
	if a.Due {
		out = append(out, wrap(theme.Warning.Render("re-audit due: "+a.Why), w)...)
	}
	if a.ModelNote != "" {
		out = append(out, wrap(theme.Dim.Render(a.ModelNote), w)...)
	}
	return out
}

// ---------------------------------------------------------------- accept review

type auditReviewMsg struct {
	key    string
	review workflows.AuditReview
	err    error
}

// isAuditAccept says st is the accept stage of the workflow auditor, whose
// approval stores the record and installs the proposal.
func (m *Model) isAuditAccept(st workflow.Stage) bool {
	return m.plan.view.Workflow.ID == workflow.AuditorID && st.ID == workflow.AuditAcceptStage
}

// auditReviewCmd asks the app layer to read the audit (I/O in a Cmd).
func (m *Model) auditReviewCmd(key string) tea.Cmd {
	if m.opts.Workflows == nil {
		return nil
	}
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		r, err := wf.ReviewAudit(ctx, env, key)
		return auditReviewMsg{key: key, review: r, err: err}
	}
}

func (m *Model) onAuditReviewMsg(msg auditReviewMsg) {
	if msg.key != m.plan.key {
		return
	}
	if msg.err != nil {
		msg.review = workflows.AuditReview{Problems: []string{msg.err.Error()}}
	}
	m.plan.audit, m.plan.auditKey = msg.review, msg.key
}

func (m *Model) auditBlockers() string {
	if why := m.plan.audit.Blockers(); len(why) > 0 {
		return strings.Join(why, "; ")
	}
	return "no review yet"
}

// auditReviewLines renders the audit review shown above accept.md.
func (m *Model) auditReviewLines(w int) []string {
	r := m.plan.audit
	if m.plan.auditKey != m.plan.key {
		return []string{theme.Dim.Render("Reading the audit…"), ""}
	}
	out := []string{theme.Title.Render("Audit review") + theme.Dim.Render(" · read by Grimoire just now, not written by the agent")}
	add := func(s string) { out = append(out, wrap(s, max(w-1, 1))...) }
	if r.ID != "" {
		add(theme.Dim.Render("workflow ") + theme.Text.Render(r.ID) + theme.Dim.Render(" · "+r.Kind))
	}
	if len(r.Dimensions) > 0 {
		add(theme.Dim.Render("score    ") + theme.Text.Render(fmt.Sprintf("%d · %s", r.Total, r.Band)) + theme.Dim.Render(" · model reported: "+r.Model))
		for _, d := range r.Dimensions {
			add(theme.Dim.Render(fmt.Sprintf("  %-12s %-10s %3d (weight %d)", d.ID, d.Band, d.Level, d.Weight)))
		}
		add(theme.Dim.Render(fmt.Sprintf("findings %d error(s) · %d warning(s)", r.FindingErrors, r.FindingWarnings)))
	}
	switch {
	case !r.HasProposal:
		add(theme.Dim.Render("edit     none proposed: approving only stores the audit record"))
	case r.SameAsInstalled:
		add(theme.Dim.Render("edit     identical to the installed version " + r.Replaces + ": approving only stores the audit record"))
	default:
		target := "installs as a new version of " + r.ID + " (replaces " + r.Replaces + ")"
		if r.Kind == workflow.AuditBuiltin {
			target = "makes a custom copy of the built-in " + r.ID + ": it stops receiving built-in updates (the original stays in the history)"
		}
		add(theme.Dim.Render("edit     ") + theme.Warning.Render(target))
		add(theme.Dim.Render(fmt.Sprintf("lint     %d error(s) · %d warning(s)", len(r.LintErrors), len(r.LintWarnings))))
		for _, f := range r.LintErrors {
			add("  " + theme.Bad.Render("✗ "+f.Rule+": "+f.Message))
		}
		for _, f := range r.LintWarnings {
			add("  " + theme.Warning.Render("! "+f.Rule+": "+f.Message))
		}
		for _, l := range strings.Split(strings.TrimRight(r.Diff, "\n"), "\n") {
			switch {
			case strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++"):
				out = append(out, theme.Info.Render(truncRight(workflow.SafeText(l), max(w-1, 1))))
			case strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---"):
				out = append(out, theme.Bad.Render(truncRight(workflow.SafeText(l), max(w-1, 1))))
			default:
				out = append(out, theme.Dim.Render(truncRight(workflow.SafeText(l), max(w-1, 1))))
			}
		}
	}
	if r.Hash != "" {
		add(theme.Dim.Render("hash     ") + theme.Text.Render(r.Hash[:min(12, len(r.Hash))]) + theme.Dim.Render(" · approving stores and installs exactly this"))
	}
	for _, p := range r.Problems {
		add(theme.Bad.Render("✗ " + p))
	}
	return append(out, theme.Dim.Render(strings.Repeat("─", max(w-1, 1))))
}
