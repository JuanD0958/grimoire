package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/glamour/v2"
	"charm.land/lipgloss/v2"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// Workflows is the subset of the workflow service the TUI uses.
type Workflows interface {
	List(ctx context.Context, env environment.Environment) ([]workflows.Summary, error)
	Resolve(ctx context.Context, env environment.Environment, id string) (workflow.Effective, error)
	ScaffoldOverride(ctx context.Context, env environment.Environment, id string) (string, error)
	ForTask(ctx context.Context, env environment.Environment, key string) (workflows.TaskView, error)
	Adopt(ctx context.Context, env environment.Environment, key string) error
	OnPrompt(ctx context.Context, env environment.Environment, key, prompt string) (bool, error)
	ScanArtifacts(ctx context.Context, env environment.Environment, key string) ([]string, error)
	ApproveStage(ctx context.Context, env environment.Environment, key, stageID string, opts workflows.ApproveOptions) (workflows.ApproveResult, error)
	ReviewDraft(ctx context.Context, env environment.Environment, key string) (workflows.DraftReview, error)
	ReviewAudit(ctx context.Context, env environment.Environment, key string) (workflows.AuditReview, error)
	Reject(ctx context.Context, env environment.Environment, key, stageID, note string) error
	Skip(ctx context.Context, env environment.Environment, key, stageID string) error
	Next(ctx context.Context, env environment.Environment, key string) (workflow.Stage, bool, string, error)
	Artifact(ctx context.Context, env environment.Environment, key, name string) (string, error)
	Suggest(ctx context.Context, env environment.Environment, key, issueType string) workflows.Choice
	Select(ctx context.Context, env environment.Environment, key, id string) error
	Waiting(ctx context.Context, env environment.Environment, keys []string) map[string][]workflow.EvidenceRequest
	BuiltinUpdates(ctx context.Context) ([]ports.BuiltinStatus, error)
	UpdateBuiltin(ctx context.Context, id string) (string, error)
}

type waitingMsg struct {
	envID string
	keys  []string
	open  map[string][]workflow.EvidenceRequest
}

// waitingCmd refreshes open evidence requests for keys.
func (m *Model) waitingCmd(keys []string) tea.Cmd {
	if m.opts.Workflows == nil || !m.hasEnv || len(keys) == 0 {
		return nil
	}
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		return waitingMsg{envID: env.ID, keys: keys, open: wf.Waiting(ctx, env, keys)}
	}
}

// onWaitingMsg stores open requests and announces new ones.
func (m *Model) onWaitingMsg(msg waitingMsg) tea.Cmd {
	if msg.envID != m.env.ID {
		return nil
	}
	if m.waiting == nil {
		m.waiting = map[string][]workflow.EvidenceRequest{}
	}
	changed := false
	for _, k := range msg.keys {
		prev := map[string]bool{}
		for _, r := range m.waiting[k] {
			prev[r.ID] = true
		}
		for _, r := range msg.open[k] {
			if !prev[r.ID] && m.waitingSeeded {
				m.setNotice(theme.Attention+" "+k+" needs you: "+r.ID+" "+r.Title, false)
			}
		}
		if len(prev) != len(msg.open[k]) {
			changed = true
		}
		if len(msg.open[k]) == 0 {
			delete(m.waiting, k)
		} else {
			m.waiting[k] = msg.open[k]
		}
	}
	m.waitingSeeded = true
	if changed && m.workspaceTab == tabPlan {
		return m.planTabCmd()
	}
	return nil
}

type planState struct {
	key      string // task shown in the Plan tab
	view     workflows.TaskView
	loaded   bool
	err      string
	idx      int               // selected stage
	artifact map[string]string // stage id → rendered artifact
	scroll   int
	note     textinput.Model
	scans    int
	// review is Grimoire's reading of the creator's draft (key: the task it
	// belongs to), shown above install.md and quoted when approving.
	review    workflows.DraftReview
	reviewKey string
	// audit is the same for the auditor's accept stage.
	audit    workflows.AuditReview
	auditKey string
	// confirm is a pending confirm (a question and the answer keys) for a, s or
	// A; the next key answers it.
	confirm *planConfirm
}

type planConfirmKind int

const (
	confirmApprove planConfirmKind = iota + 1
	confirmSkip
	confirmAdopt
	confirmRescore
)

// planConfirm is what the next key in the Plan tab confirms (y) or cancels.
type planConfirm struct {
	kind  planConfirmKind
	key   string // task
	stage workflow.Stage
	open  int // open evidence requests when asked (approve)
	// opts are the approve options fixed when asked, so a draft that changes
	// before y is refused by the service instead of installed unseen.
	opts workflows.ApproveOptions
	// workflow is the workflow to re-score (confirmRescore).
	workflow string
}

// text is the question; the answer keys are on a second line so a narrow
// pane never cuts them off.
func (c planConfirm) text() string {
	switch c.kind {
	case confirmApprove:
		return fmt.Sprintf("Approve %s with %d evidence request(s) still open? They are skipped and it can't be undone.", c.stage.Name, c.open)
	case confirmSkip:
		return fmt.Sprintf("Skip %s? It can't be undone.", c.stage.Name)
	case confirmRescore:
		return fmt.Sprintf("Re-audit %s now to score the new version? A new audit session opens and starts by itself; the score is stored without a review.", c.workflow)
	}
	return "Adopt the updated workflow? It regenerates the skills and can't be undone."
}

const confirmKeys = "y confirm · any other key cancels"

func newPlanState() planState {
	p := planState{artifact: map[string]string{}}
	p.note = textinput.New()
	p.note.Prompt = "Note › "
	p.note.Placeholder = "what should change?"
	p.note.CharLimit = 2000
	return p
}

// planTask is the task the Plan tab shows: the attached session's task, or
// the selected Tickets-tab row's task.
func (m *Model) planTask() (string, bool) {
	if v, ok := m.currentView(); ok {
		return v.TaskKey, true
	}
	if row, ok := m.selectedRow(); ok && row.hasTask {
		return row.task.Key, true
	}
	return "", false
}

// ---------------------------------------------------------------- messages

type planMsg2 struct {
	key  string
	view workflows.TaskView
	err  error
}

type reviewMsg struct {
	key    string
	review workflows.DraftReview
	err    error
}

type artifactMsg struct {
	key, stage, rendered string
}

type wfActionMsg struct {
	notice string
	err    error
	key    string
	send   string // text to type into the session (f / reject follow-up)
	// offerRescore is the workflow whose edit an audit just installed: the
	// Plan tab asks whether to re-score the new version.
	offerRescore string
}

type scannedMsg struct {
	key     string
	changed []string
}

// ---------------------------------------------------------------- commands

func (m *Model) planTabCmd() tea.Cmd {
	key, ok := m.planTask()
	if !ok || m.opts.Workflows == nil || !m.hasEnv {
		return nil
	}
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		v, err := wf.ForTask(ctx, env, key)
		return planMsg2{key: key, view: v, err: err}
	}
}

func (m *Model) artifactCmd(key string, st workflow.Stage) tea.Cmd {
	if m.isCreatorInstall(st) {
		return tea.Batch(m.artifactCmd1(key, st), m.reviewCmd(key))
	}
	if m.isAuditAccept(st) {
		return tea.Batch(m.artifactCmd1(key, st), m.auditReviewCmd(key))
	}
	return m.artifactCmd1(key, st)
}

// isCreatorInstall says st is the install stage of the workflow creator,
// whose approval installs the draft.
func (m *Model) isCreatorInstall(st workflow.Stage) bool {
	return m.plan.view.Workflow.ID == workflow.CreatorID && st.ID == workflow.CreatorInstallStage
}

// reviewCmd asks the app layer to read the draft (I/O in a Cmd).
func (m *Model) reviewCmd(key string) tea.Cmd {
	if m.opts.Workflows == nil {
		return nil
	}
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	return func() tea.Msg {
		r, err := wf.ReviewDraft(ctx, env, key)
		return reviewMsg{key: key, review: r, err: err}
	}
}

func (m *Model) artifactCmd1(key string, st workflow.Stage) tea.Cmd {
	if len(st.Outputs) == 0 || m.opts.Workflows == nil {
		return nil
	}
	wf, ctx, env, width := m.opts.Workflows, m.ctx, m.env, max(m.paneSize.Cols-2, 30)
	return func() tea.Msg {
		md, err := wf.Artifact(ctx, env, key, st.Outputs[0])
		if err != nil {
			return artifactMsg{key: key, stage: st.ID, rendered: theme.Bad.Render(err.Error())}
		}
		if strings.TrimSpace(md) == "" {
			return artifactMsg{key: key, stage: st.ID, rendered: theme.Dim.Render(st.Outputs[0] + " not written yet. Run /grimoire:" + st.Skill + " (f).")}
		}
		out := md
		if r, err := glamour.NewTermRenderer(glamour.WithStandardStyle("dark"), glamour.WithWordWrap(width)); err == nil {
			if s, err := r.Render(md); err == nil {
				out = s
			}
		}
		return artifactMsg{key: key, stage: st.ID, rendered: strings.Trim(out, "\n")}
	}
}

// wfAction runs a state-changing plan action; it is not cancellable.
func (m *Model) wfAction(busy string, fn func() (string, string, error)) tea.Cmd {
	return m.wfActionCtx(busy, false, func(context.Context) (string, string, error) { return fn() })
}

// wfActionCtx is wfAction for a read-only action that Esc may cancel: fn gets
// the action's own context.
func (m *Model) wfActionCtx(busy string, cancellable bool, fn func(context.Context) (string, string, error)) tea.Cmd {
	key, _ := m.planTask()
	return m.runBusy(busy, cancellable, func(ctx context.Context) tea.Msg {
		notice, send, err := fn(ctx)
		return wfActionMsg{notice: notice, err: err, key: key, send: send}
	})
}

// runNextStage is `f`: check readiness, then type /grimoire:<skill> into the
// task's live session (the runtime submits it as a prompt).
func (m *Model) runNextStage() tea.Cmd {
	key, ok := m.planTask()
	if !ok || m.opts.Workflows == nil {
		m.setNotice("Select a task first", true)
		return nil
	}
	if _, live := m.liveFor(key); !live {
		m.setNotice("Open "+key+"'s session first (⏎), then press f", true)
		return nil
	}
	wf, env := m.opts.Workflows, m.env
	return m.wfActionCtx("Checking next stage…", true, func(ctx context.Context) (string, string, error) {
		st, ready, why, err := wf.Next(ctx, env, key)
		switch {
		case err != nil:
			return "", "", err
		case st.ID == "":
			return why, "", nil
		case !ready && strings.HasPrefix(why, st.Name):
			return "", "", errors.New(why)
		case !ready:
			return "", "", fmt.Errorf("%s is blocked: %s", st.Name, why)
		}
		return "Running " + st.Name, "/grimoire:" + st.Skill, nil
	})
}

func (m *Model) scanCmd(keys []string) tea.Cmd {
	if m.opts.Workflows == nil || len(keys) == 0 {
		return nil
	}
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	var cmds []tea.Cmd
	for _, k := range keys {
		cmds = append(cmds, func() tea.Msg {
			ch, _ := wf.ScanArtifacts(ctx, env, k)
			return scannedMsg{key: k, changed: ch}
		})
	}
	return tea.Batch(cmds...)
}

// onEvents feeds hook events to the workflow engine: a "/grimoire:<skill>"
// prompt marks its stage in-progress. Every 4th poll (≈1 s) the output
// artifacts of live tasks are scanned for stage transitions.
func (m *Model) onEvents(events []sessions.TaskEvent) tea.Cmd {
	var cmds []tea.Cmd
	if c := m.refreshOnEvents(events); c != nil {
		cmds = append(cmds, c)
	}
	if m.opts.Workflows == nil {
		return tea.Batch(cmds...)
	}
	wf, ctx := m.opts.Workflows, m.ctx
	for _, e := range events {
		if e.Event.Kind != session.EventPrompt {
			continue
		}
		if _, ok := workflow.SkillFromPrompt(e.Event.Detail); !ok {
			continue
		}
		cmds = append(cmds, func() tea.Msg {
			_, err := wf.OnPrompt(ctx, e.Env, e.Task, e.Event.Detail)
			return wfActionMsg{err: err, key: e.Task}
		})
	}
	m.plan.scans++
	if m.plan.scans%4 == 0 {
		var keys []string
		for _, v := range m.live {
			if v.State.Live() && v.EnvID == m.env.ID {
				keys = append(keys, v.TaskKey)
			}
		}
		cmds = append(cmds, m.scanCmd(keys), m.waitingCmd(keys))
	}
	return tea.Batch(cmds...)
}

// refreshOnEvents reloads the visible Activity tab when its task got hook
// events, and the Changes tab when the agent finished a turn.
func (m *Model) refreshOnEvents(events []sessions.TaskEvent) tea.Cmd {
	if m.workspaceTab < tabContext {
		return nil
	}
	for _, e := range events {
		if e.Task != m.ws.key || e.Env.ID != m.env.ID {
			continue
		}
		if m.workspaceTab == tabActivity || m.workspaceTab == tabChanges && e.Event.Kind == session.EventStop {
			return m.wsTabCmd()
		}
	}
	return nil
}

// ---------------------------------------------------------------- update

func (m *Model) onPlanMsg(msg planMsg2) tea.Cmd {
	if key, ok := m.planTask(); !ok || key != msg.key {
		return nil
	}
	if m.plan.key != msg.key {
		m.plan.idx, m.plan.scroll = 0, 0
		m.plan.artifact = map[string]string{}
	}
	m.plan.key, m.plan.view, m.plan.loaded = msg.key, msg.view, true
	m.plan.err = ""
	if msg.err != nil {
		m.plan.err = msg.err.Error()
	} else if msg.view.Err != nil {
		m.plan.err = msg.view.Err.Error()
	}
	if m.plan.idx >= len(msg.view.Workflow.Stages) {
		m.plan.idx = 0
	}
	// Default selection: the stage awaiting approval, else the next stage.
	if m.plan.idx == 0 {
		for i, s := range msg.view.Workflow.Stages {
			if msg.view.State.State(s.ID).State == workflow.AwaitingApproval {
				m.plan.idx = i
				break
			}
		}
	}
	if st, ok := m.planStage(); ok {
		return m.artifactCmd(msg.key, st)
	}
	return nil
}

func (m *Model) planStage() (workflow.Stage, bool) {
	stages := m.plan.view.Workflow.Stages
	if m.plan.idx < 0 || m.plan.idx >= len(stages) {
		return workflow.Stage{}, false
	}
	return stages[m.plan.idx], true
}

func (m *Model) onWfAction(msg wfActionMsg) tea.Cmd {
	cancelled := m.endBusy(msg.err)
	switch {
	case cancelled:
		m.setCancelled()
	case msg.err != nil:
		m.setNotice(msg.err.Error(), true)
	case msg.notice != "":
		m.setNotice(msg.notice, false)
	}
	if msg.err == nil && msg.offerRescore != "" && m.opts.Auditor != nil {
		m.plan.confirm = &planConfirm{kind: confirmRescore, key: msg.key, workflow: msg.offerRescore}
	}
	if msg.send != "" {
		if id, ok := m.liveFor(msg.key); ok {
			m.opts.Sessions.TypeText(id, msg.send)
			m.attach(id)
			m.mode = modeTERM
			m.workspaceTab = 0
		}
	}
	return m.planTabCmd()
}

// onPlanKey handles keys when the Plan tab has focus (NAV mode).
func (m *Model) onPlanKey(k string) (tea.Model, tea.Cmd, bool) {
	key, ok := m.planTask()
	if !ok || m.opts.Workflows == nil {
		return m, nil, false
	}
	st, hasStage := m.planStage()
	n := len(m.plan.view.Workflow.Stages)
	if c := m.plan.confirm; c != nil {
		m.plan.confirm = nil // the next key answers it, whatever it is
		if k == "y" && c.key == key {
			return m, m.runConfirm(*c), true
		}
		return m, nil, true
	}
	switch k {
	case "j", "down":
		if n > 0 {
			m.plan.idx = (m.plan.idx + 1) % n
			m.plan.scroll = 0
			st, _ := m.planStage()
			return m, m.artifactCmd(key, st), true
		}
	case "k", "up":
		if n > 0 {
			m.plan.idx = (m.plan.idx - 1 + n) % n
			m.plan.scroll = 0
			st, _ := m.planStage()
			return m, m.artifactCmd(key, st), true
		}
	case "pgdown", "ctrl+d", "space":
		m.plan.scroll += 10
		return m, nil, true
	case "pgup", "ctrl+u":
		m.plan.scroll = max(m.plan.scroll-10, 0)
		return m, nil, true
	case "a":
		if hasStage {
			if !m.canApprove(st) {
				m.setNotice(st.Name+" isn't awaiting approval · "+string(m.plan.view.State.State(st.ID).State), true)
				return m, nil, true
			}
			opts, cmd, ok := m.approveGate(key, st)
			if !ok {
				return m, cmd, true
			}
			if open := len(m.openEvidence()); open > 0 {
				m.plan.confirm = &planConfirm{kind: confirmApprove, key: key, stage: st, open: open, opts: opts}
				return m, nil, true
			}
			return m, m.approveCmd(key, st, opts), true
		}
	case "r":
		if hasStage {
			m.modal = modalReject
			m.plan.note.SetValue("")
			return m, m.plan.note.Focus(), true
		}
	case "s":
		if hasStage {
			if !st.Optional {
				m.setNotice(st.Name+" can't be skipped", true)
				return m, nil, true
			}
			m.plan.confirm = &planConfirm{kind: confirmSkip, key: key, stage: st}
			return m, nil, true
		}
	case "A":
		if m.plan.view.Changed {
			m.plan.confirm = &planConfirm{kind: confirmAdopt, key: key}
			return m, nil, true
		}
	}
	return m, nil, false
}

// canApprove says a is valid for st: it awaits approval or is approved and stale.
func (m *Model) canApprove(st workflow.Stage) bool {
	if st.Approval != workflow.ApprovalAfter {
		return false
	}
	s := m.plan.view.State.State(st.ID)
	return s.State == workflow.AwaitingApproval || (s.State == workflow.Approved && s.Stale)
}

func (m *Model) openEvidence() []workflow.EvidenceRequest {
	return workflow.OpenEvidence(m.plan.view.Evidence)
}

// approveGate checks what approving st needs before anything is asked or run:
// the creator's install stage needs a reviewed draft, whose hash it quotes.
func (m *Model) approveGate(key string, st workflow.Stage) (workflows.ApproveOptions, tea.Cmd, bool) {
	opts := workflows.ApproveOptions{}
	if m.isCreatorInstall(st) {
		if m.plan.reviewKey != key || m.plan.review.Hash == "" {
			m.setNotice("The draft can't be installed yet: "+m.reviewBlockers(), true)
			return opts, m.reviewCmd(key), false
		}
		opts.DraftHash = m.plan.review.Hash
	}
	if m.isAuditAccept(st) {
		if m.plan.auditKey != key || m.plan.audit.Hash == "" {
			m.setNotice("The audit can't be accepted yet: "+m.auditBlockers(), true)
			return opts, m.auditReviewCmd(key), false
		}
		opts.DraftHash = m.plan.audit.Hash
	}
	return opts, nil, true
}

func (m *Model) approveCmd(key string, st workflow.Stage, opts workflows.ApproveOptions) tea.Cmd {
	wf, env := m.opts.Workflows, m.env
	return m.runBusy("Approving…", false, func(ctx context.Context) tea.Msg {
		res, err := wf.ApproveStage(ctx, env, key, st.ID, opts)
		notice := st.Name + " approved"
		if res.Notice != "" {
			notice += " · " + res.Notice
		}
		return wfActionMsg{notice: notice, err: err, key: key, offerRescore: res.OfferRescore}
	})
}

// runConfirm runs a confirmed action after checking it is still valid.
func (m *Model) runConfirm(c planConfirm) tea.Cmd {
	wf, ctx, env := m.opts.Workflows, m.ctx, m.env
	key := c.key
	switch c.kind {
	case confirmApprove:
		st, ok := m.stageByID(c.stage.ID)
		if !ok || !m.canApprove(st) {
			m.setNotice(c.stage.Name+" isn't awaiting approval any more", true)
			return nil
		}
		return m.approveCmd(key, st, c.opts)
	case confirmRescore:
		return m.startRescoreCmd(c.workflow)
	case confirmSkip:
		st, ok := m.stageByID(c.stage.ID)
		if !ok || !st.Optional {
			m.setNotice(c.stage.Name+" can't be skipped", true)
			return nil
		}
		return m.wfAction("Skipping…", func() (string, string, error) {
			return st.Name + " skipped", "", wf.Skip(ctx, env, key, st.ID)
		})
	}
	if !m.plan.view.Changed {
		m.setNotice("The workflow hasn't changed", true)
		return nil
	}
	return m.wfAction("Adopting workflow…", func() (string, string, error) {
		return "Adopted the updated workflow · resume the session to load new skills", "", wf.Adopt(ctx, env, key)
	})
}

func (m *Model) stageByID(id string) (workflow.Stage, bool) {
	return m.plan.view.Workflow.Stage(id)
}

func (m *Model) onRejectKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.modal = modalNone
		return m, nil
	case "enter":
		key, _ := m.planTask()
		st, ok := m.planStage()
		if !ok {
			m.modal = modalNone
			return m, nil
		}
		note := strings.TrimSpace(m.plan.note.Value())
		wf, ctx, env := m.opts.Workflows, m.ctx, m.env
		m.modal = modalNone
		send := ""
		if _, live := m.liveFor(key); live && len(st.Outputs) > 0 {
			send = fmt.Sprintf("Revise %s based on the %s feedback in feedback.md (task folder).", st.Outputs[0], st.Name)
		}
		return m, m.wfAction("Rejecting…", func() (string, string, error) {
			return st.Name + " sent back with feedback", send, wf.Reject(ctx, env, key, st.ID, note)
		})
	}
	var cmd tea.Cmd
	m.plan.note, cmd = m.plan.note.Update(msg)
	return m, cmd
}

// ---------------------------------------------------------------- views

func stateGlyph(s workflow.StageStatus) string {
	switch s.State {
	case workflow.InProgress:
		return theme.Good.Render("◐")
	case workflow.AwaitingApproval:
		return theme.Warning.Render(theme.Attention)
	case workflow.Approved:
		if s.Stale {
			return theme.Warning.Render("✔")
		}
		return lipgloss.NewStyle().Foreground(theme.Accent).Render("✔")
	case workflow.Done:
		return theme.Good.Render("✓")
	case workflow.Skipped:
		return theme.Dim.Render("⤼")
	}
	return theme.Dim.Render("○")
}

func (m *Model) planLines(w, h int) []string {
	key, ok := m.planTask()
	switch {
	case m.opts.Workflows == nil:
		return []string{theme.Dim.Render("Workflows unavailable.")}
	case !ok:
		return strings.Split(place(w, h, theme.Dim.Render("Select a task (Tickets tab) or open a session to see its plan.")), "\n")
	case !m.plan.loaded || m.plan.key != key:
		return []string{theme.Dim.Render("Loading " + key + "…")}
	case m.plan.err != "":
		return wrap(theme.Bad.Render(m.plan.err), w)
	}
	v := m.plan.view
	var lines []string
	head := theme.Text.Bold(true).Render(v.Workflow.Name) + theme.Dim.Render(" · "+string(v.Workflow.Source))
	if v.Workflow.Extends != "" {
		head += theme.Dim.Render(" override")
	}
	lines = append(lines, head)
	if v.Changed {
		lines = append(lines, theme.Warning.Render("Workflow changed since this task started · A adopt"))
	}
	if msg, ok := v.ArchiveNudge(false); ok {
		lines = append(lines, theme.Dim.Render(truncRight(msg, w)))
	}
	if open := workflow.OpenEvidence(v.Evidence); len(open) > 0 {
		lines = append(lines, theme.Warning.Render(fmt.Sprintf("%s Waiting for you (%d) · answer in the session; the agent records the result in evidence.md", theme.Attention, len(open))))
		for _, r := range open {
			lines = append(lines, "  "+theme.Warning.Render(r.ID)+" "+truncRight(r.Title, w-8))
		}
	}
	for i, s := range v.Workflow.Stages {
		st := v.State.State(s.ID)
		label := fmt.Sprintf("%s %-15s %s", stateGlyph(st), s.Name, theme.Dim.Render("/grimoire:"+s.Skill))
		if s.Model != "" {
			// The model Grimoire asks for, not a promise of what ran; spread
			// truncates this label before the state on a narrow pane.
			label += theme.Dim.Render(" · model " + s.Model)
		}
		state := theme.Dim.Render(string(st.State))
		switch {
		case st.Stale:
			state = theme.Warning.Render("approved · stale")
		case st.State == workflow.AwaitingApproval:
			state = theme.Warning.Render("awaiting approval")
		case st.State == workflow.Approved && st.Approval != nil:
			state = theme.Dim.Render("approved · " + st.Approval.At.Local().Format("15:04"))
		}
		lines = append(lines, selectRow(i == m.plan.idx, spread(label, state, w-1)))
	}
	lines = append(lines, theme.Dim.Render(strings.Repeat("─", w)))
	footer := m.planFooter(w)
	rest := h - len(lines) - len(footer)
	art := strings.Split(m.plan.artifact[m.stageKey()], "\n")
	if st, ok := m.planStage(); ok && m.isCreatorInstall(st) {
		art = append(m.reviewLines(w), art...)
	}
	if st, ok := m.planStage(); ok && m.isAuditAccept(st) {
		art = append(m.auditReviewLines(w), art...)
	}
	if m.plan.scroll > 0 && m.plan.scroll < len(art) {
		art = art[m.plan.scroll:]
	}
	lines = append(lines, fitRows(art, max(rest, 0))...)
	return append(lines, footer...)
}

// planFooter is the pending confirm, or the hints for what the selected
// stage allows.
func (m *Model) planFooter(w int) []string {
	key, _ := m.planTask()
	if c := m.plan.confirm; c != nil && c.key == key {
		var out []string
		for _, l := range wrap(c.text(), w) {
			out = append(out, theme.Warning.Render(l))
		}
		return append(out, theme.KeyHint.Render(confirmKeys))
	}
	st, ok := m.planStage()
	parts := []string{"j/k stage"}
	if ok && m.canApprove(st) {
		if open := m.openEvidence(); len(open) > 0 {
			parts = []string{fmt.Sprintf("%d evidence request(s) still open · approving asks to confirm", len(open)), "a approve"}
		} else {
			parts = append(parts, "a approve")
		}
	}
	parts = append(parts, "r reject")
	if ok && st.Optional {
		parts = append(parts, "s skip")
	}
	parts = append(parts, "f run next", "pgdn scroll")
	return []string{theme.Info.Render(strings.Join(parts, " · "))}
}

func (m *Model) stageKey() string {
	if st, ok := m.planStage(); ok {
		return st.ID
	}
	return ""
}

func (m *Model) onReviewMsg(msg reviewMsg) {
	if msg.key != m.plan.key {
		return
	}
	if msg.err != nil {
		msg.review = workflows.DraftReview{Problems: []string{msg.err.Error()}}
	}
	m.plan.review, m.plan.reviewKey = msg.review, msg.key
}

func (m *Model) reviewBlockers() string {
	if why := m.plan.review.Blockers(); len(why) > 0 {
		return strings.Join(why, "; ")
	}
	return "no review yet"
}

// reviewLines renders the draft review shown above install.md.
func (m *Model) reviewLines(w int) []string {
	r := m.plan.review
	if m.plan.reviewKey != m.plan.key {
		return []string{theme.Dim.Render("Reading the draft…"), ""}
	}
	out := []string{theme.Title.Render("Draft review") + theme.Dim.Render(" · read by Grimoire just now, not written by the agent")}
	add := func(s string) { out = append(out, wrap(s, max(w-1, 1))...) }
	if r.ID != "" {
		target := "new workflow"
		if r.Replaces != "" {
			target = "replaces version " + r.Replaces
		}
		if r.SameAsInstalled {
			target = "identical to installed version " + r.Replaces + ": approving only records the approval"
		}
		add(theme.Dim.Render("workflow ") + theme.Text.Render(r.ID) + theme.Dim.Render(" · "+target+" · "+string(r.Mode)))
		add(theme.Dim.Render("stages   ") + theme.Text.Render(strings.Join(r.Stages, ", ")))
	}
	if r.Hash != "" {
		add(theme.Dim.Render("hash     ") + theme.Text.Render(r.Hash[:min(12, len(r.Hash))]) + theme.Dim.Render(" · approving installs exactly this draft"))
	}
	add(theme.Dim.Render(fmt.Sprintf("lint     %d error(s) · %d warning(s)", len(r.Errors), len(r.Warnings))))
	for _, f := range r.Errors {
		add("  " + theme.Bad.Render("✗ "+f.Rule+": "+f.Message))
	}
	for _, f := range r.Warnings {
		add("  " + theme.Warning.Render("! "+f.Rule+": "+f.Message))
	}
	for _, p := range r.Problems {
		add(theme.Bad.Render("✗ " + p))
	}
	return append(out, theme.Dim.Render(strings.Repeat("─", max(w-1, 1))))
}

func (m *Model) onArtifactMsg(msg artifactMsg) {
	if msg.key == m.plan.key {
		m.plan.artifact[msg.stage] = msg.rendered
	}
}

func (m *Model) rejectView() string {
	st, _ := m.planStage()
	var b strings.Builder
	b.WriteString(theme.Title.Render("Reject "+st.Name) + "\n\n")
	b.WriteString(theme.Dim.Render("The note is appended to feedback.md and the stage goes back to in-progress.") + "\n")
	b.WriteString(theme.Dim.Render("If the session is running, Grimoire asks the agent to revise.") + "\n\n")
	b.WriteString(m.plan.note.View() + "\n\n")
	b.WriteString(theme.Dim.Render("⏎ reject · esc cancel"))
	return theme.Modal().Width(min(72, m.w-4)).Render(b.String())
}

// skillsChanged is the Q-07 badge: the session's skills were generated from
// an older workflow than the one now in effect.
func (m *Model) skillsChanged(v sessions.View) bool {
	return v.State.Live() && v.WorkflowHash != "" && m.plan.loaded && m.plan.key == v.TaskKey &&
		m.plan.view.Workflow.Hash != "" && m.plan.view.Workflow.Hash != v.WorkflowHash
}
