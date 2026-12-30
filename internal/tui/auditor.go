package tui

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Auditor starts workflow-auditor sessions (the auditor service): it creates
// the ticketless task and stages its files; the session is opened here.
type Auditor interface {
	Start(ctx context.Context, env environment.Environment, id string) (task.Task, error)
	// Rescore starts an audit that only scores the installed workflow.
	Rescore(ctx context.Context, env environment.Environment, id string) (task.Task, error)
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

// startRescoreCmd creates the re-score task, opens its session and arms the
// automatic start of its first stage (see autoRunTick).
func (m *Model) startRescoreCmd(id string) tea.Cmd {
	au, sess, env := m.opts.Auditor, m.opts.Sessions, m.env
	return m.runBusy("Starting the re-score…", false, func(ctx context.Context) tea.Msg {
		tk, err := au.Rescore(ctx, env, id)
		if err != nil {
			return openedMsg{err: err}
		}
		sid, err := sess.StartNew(ctx, env, tk)
		return openedMsg{id: sid, err: err, autoRunKey: tk.Key}
	})
}

// autoRunMsg is the result of looking up the first stage of an armed task.
type autoRunMsg struct {
	key  string
	send string
	err  error
}

// autoRunTick types the first stage into every armed re-score session once it
// is idle (its start hook has fired), so the re-score needs no key from the
// developer. It runs on every poll and does I/O only inside a Cmd.
func (m *Model) autoRunTick() tea.Cmd {
	if len(m.autoRun) == 0 || m.opts.Workflows == nil {
		return nil
	}
	var cmds []tea.Cmd
	for key := range m.autoRun {
		ready := false
		for _, v := range m.live {
			if v.TaskKey == key && v.EnvID == m.env.ID && v.State.Live() && v.Activity == session.Idle {
				ready = true
			}
		}
		if !ready {
			continue
		}
		delete(m.autoRun, key)
		wf, ctx, env, k := m.opts.Workflows, m.ctx, m.env, key
		cmds = append(cmds, func() tea.Msg {
			st, ready, why, err := wf.Next(ctx, env, k)
			switch {
			case err != nil:
				return autoRunMsg{key: k, err: err}
			case st.ID == "" || !ready:
				return autoRunMsg{key: k, err: fmt.Errorf("the re-score can't start: %s", why)}
			}
			return autoRunMsg{key: k, send: "/grimoire:" + st.Skill}
		})
	}
	return tea.Batch(cmds...)
}

func (m *Model) onAutoRunMsg(msg autoRunMsg) {
	if msg.err != nil {
		m.setNotice(msg.err.Error(), true)
		return
	}
	if id, ok := m.liveFor(msg.key); ok {
		m.opts.Sessions.TypeText(id, msg.send)
		m.setNotice("Re-scoring: the result is stored automatically when the report is written", false)
	}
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

// bandRender colours s by band: green for Pass and Acceptable, amber for
// Needs work, red for Poor. The band word and glyph always travel with it, so
// colour is never the only signal.
func bandRender(band, s string) string {
	switch band {
	case workflow.BandPass, workflow.BandAcceptable:
		return theme.Good.Render(s)
	case workflow.BandNeedsWork:
		return theme.Warning.Render(s)
	}
	return theme.Bad.Render(s)
}

// scoreText is "score: 58" with the number coloured by band.
func scoreText(total int, band string) string {
	return theme.Dim.Render("score: ") + bandRender(band, fmt.Sprint(total))
}

// auditTag is the row tag of an audited workflow: the score, coloured by band,
// and "(outdated)" when the workflow changed (or the rubric did) since.
func auditTag(a *workflows.AuditStatus) string {
	tag := scoreText(a.Total, a.Band)
	if a.Due {
		tag += " " + theme.Dim.Render("(outdated)")
	}
	return tag
}

// dimLine is one row of the dimension table: glyph, band, id, level, weight
// and, when there is room, the reason.
func dimLine(d workflows.AuditDimensionReview, w int) string {
	head := fmt.Sprintf("%-10s %-11s %3d w%-2d", d.Band, d.ID, d.Level, d.Weight)
	line := bandRender(d.Band, workflow.BandGlyph(d.Band)+" "+head)
	if room := w - 2 - utf8.RuneCountInString(head) - 2; room > 12 && d.Reason != "" {
		line += "  " + theme.Dim.Render(truncRight(workflow.SafeText(d.Reason), room))
	}
	return line
}

// findingLine is one row of the findings table: severity glyph, rule, where
// (stage and dimension) and the message.
func findingLine(f workflow.AuditFinding, w int) string {
	where := f.Dimension
	if f.Stage != "" {
		where = f.Stage + "·" + f.Dimension
	}
	rule := truncRight(f.Rule, 10)
	where = truncRight(where, 20)
	head := fmt.Sprintf("%s %-7s %-10s %-20s ", workflow.SeverityGlyph(f.Severity), f.Severity, rule, where)
	style := theme.Warning
	if f.Severity == workflow.SeverityError {
		style = theme.Bad
	}
	line := style.Render(head)
	if room := w - utf8.RuneCountInString(head); room > 8 {
		line += theme.Text.Render(truncRight(workflow.SafeText(f.Message), room))
	}
	return line
}

// auditLines is the audit section of a workflow's detail pane: nil for rows
// that are not audited at all (protected, repository workflows, invalid ones).
// An audited row shows the score, the dimensions worst first and the most
// important findings, read from the stored record.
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
	extra := ""
	if a.Previous != nil {
		extra += fmt.Sprintf(" · was %d", *a.Previous)
	}
	if a.Unreviewed {
		extra += " · auto-scored"
	}
	head := scoreText(a.Total, a.Band) + theme.Dim.Render(fmt.Sprintf(" · %s%s · %s · rubric v%d · model %s", a.Band, extra, date, a.RubricVersion, model))
	out := wrap(head, w)
	if a.Due {
		out = append(out, wrap(theme.Warning.Render("outdated: "+a.Why+" · audit again to rescore"), w)...)
	}
	if a.ModelNote != "" {
		out = append(out, wrap(theme.Dim.Render(a.ModelNote), w)...)
	}
	out = append(out, theme.Dim.Render("dimensions, worst first"))
	for _, d := range a.Dimensions {
		out = append(out, "  "+dimLine(d, w-2))
	}
	const maxFindings = 5
	if len(a.Findings) > 0 {
		out = append(out, theme.Dim.Render(fmt.Sprintf("findings, most important first (%d)", len(a.Findings))))
	}
	for i, f := range a.Findings {
		if i == maxFindings {
			out = append(out, theme.Dim.Render(fmt.Sprintf("  … %d more", len(a.Findings)-maxFindings)))
			break
		}
		out = append(out, "  "+findingLine(f, w-2))
	}
	return append(out, "")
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

// auditReviewLines renders the audit review shown above accept.md: the score
// Grimoire computed, the dimensions worst first, the findings ranked, and what
// approving does.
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
		add(scoreText(r.Total, r.Band) + theme.Dim.Render(" · "+r.Band+" · model reported: "+r.Model))
		out = append(out, theme.Dim.Render("dimensions, worst first"))
		for _, d := range r.Dimensions {
			out = append(out, "  "+dimLine(d, w-3))
		}
		out = append(out, theme.Dim.Render(fmt.Sprintf("findings, most important first (%d error, %d warning)", r.FindingErrors, r.FindingWarnings)))
		for _, f := range r.Findings {
			out = append(out, "  "+findingLine(f, w-3))
		}
	}
	switch {
	case r.Mode == workflow.AuditModeRescore:
		add(theme.Dim.Render("re-score Grimoire stores this score by itself once the report is written; nothing is installed"))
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
