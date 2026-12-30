package tui_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// fakeSessions is an in-memory tui.Sessions: "sessions" just record keys.
type fakeSessions struct {
	mu         sync.Mutex
	tasks      []task.Task
	views      []sessions.View
	keys       []ports.Key
	pastes     []string
	shutdown   bool
	typedTexts []string
	size       ports.Size
	notices    chan sessions.Notice
	finished   []tasks.FinishOptions
	// noWorkflowState lists tasks whose task.yaml has no workflow section yet.
	noWorkflowState map[string]bool
	wheels          []string
	scroll          ports.ScrollState
	pr              *ports.PullRequest
	prErr           error
	starts          []string      // "KEY=branch override" per StartFromTicket
	gate            chan struct{} // when set, CheckBranch blocks until it is closed
	// Busy-action hooks (busy_test.go): preflightHold blocks Preflight until
	// the context is cancelled or the channel closes; startHold blocks
	// StartFromTicket until it closes, ignoring the context.
	preflightHold chan struct{}
	preflightCtx  context.Context // context the blocked Preflight saw
	startHold     chan struct{}
	shutdownHold  chan struct{} // blocks Shutdown until closed
	// New-task failure hooks (new_task_modal_busy_test.go): createErr fails
	// CreateManual before anything is created; startNewErr fails StartNew
	// after the task exists.
	createErr   error
	startNewErr error
	lists       int // calls to fakeTasks.List
	// Preflight hooks (preflight_polish_test.go): preflightFails makes the next
	// N Preflight calls report a failed "Repository" check; preflightCalls counts them.
	preflightFails int
	preflightCalls int
	hasSessions    bool // existing tasks report earlier sessions
	badProject     bool // new tasks get a failed project.yaml check and no branch
}

func newFakeSessions() *fakeSessions {
	return &fakeSessions{
		tasks:   []task.Task{{Key: "LOCAL-1", Title: "First task", Worktree: task.Worktree{Branch: "task/local-1-first-task"}}},
		notices: make(chan sessions.Notice, 8),
	}
}

func (f *fakeSessions) WaitNotice(ctx context.Context) sessions.Notice {
	select {
	case n := <-f.notices:
		return n
	case <-ctx.Done():
		return sessions.Notice{Canceled: true}
	}
}
func (f *fakeSessions) Poll() []sessions.TaskEvent { return nil }
func (f *fakeSessions) TypeText(_ string, text string) {
	f.mu.Lock()
	f.typedTexts = append(f.typedTexts, text)
	f.mu.Unlock()
}
func (f *fakeSessions) LiveViews() []sessions.View {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sessions.View(nil), f.views...)
}
func (f *fakeSessions) LiveCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, v := range f.views {
		if v.State.Live() {
			n++
		}
	}
	return n
}
func (f *fakeSessions) History(context.Context, environment.Environment) ([]sessions.View, error) {
	return nil, nil
}
func (f *fakeSessions) ListTasks(context.Context, environment.Environment) ([]task.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]task.Task(nil), f.tasks...), nil
}
func (f *fakeSessions) SuggestScratchKey(context.Context, environment.Environment) string {
	return "LOCAL-2"
}
func (f *fakeSessions) CreateScratchTask(_ context.Context, _ environment.Environment, key, title string) (task.Task, error) {
	t := task.Task{Key: key, Title: title, Worktree: task.Worktree{Branch: task.BranchName("task/", key, title)}}
	f.mu.Lock()
	f.tasks = append(f.tasks, t)
	f.mu.Unlock()
	return t, nil
}
func (f *fakeSessions) Open(_ context.Context, env environment.Environment, t task.Task) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := "0000000" + string(rune('0'+len(f.views))) + "-0000-4000-8000-000000000000"
	f.views = append(f.views, sessions.View{ID: id, EnvID: env.ID, TaskKey: t.Key, TaskTitle: t.Title, Branch: t.Worktree.Branch, State: session.Running, Activity: session.Idle, Live: true})
	return id, nil
}
func (f *fakeSessions) Lookup(context.Context, environment.Environment, string, string) (task.Task, session.Session, error) {
	return task.Task{}, session.Session{}, nil
}
func (f *fakeSessions) Resume(_ context.Context, env environment.Environment, t task.Task, s session.Session) (string, error) {
	return f.Open(context.Background(), env, t)
}
func (f *fakeSessions) Terminate(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.views {
		if f.views[i].ID == id {
			f.views[i].State = session.Exited
		}
	}
	return nil
}
func (f *fakeSessions) Dismiss(string) {}
func (f *fakeSessions) SendWheel(_ string, x, y int, up bool) {
	f.mu.Lock()
	f.wheels = append(f.wheels, fmt.Sprintf("%d,%d,%v", x, y, up))
	f.mu.Unlock()
}
func (f *fakeSessions) RenderScrolled(_ string, off int) (string, bool) {
	return fmt.Sprintf("SCROLLED %d", off), true
}
func (f *fakeSessions) Timeline(_ context.Context, _ environment.Environment, key string, _ int) ([]sessions.TimelineEntry, error) {
	at := time.Date(2026, 12, 4, 10, 0, 0, 0, time.Local)
	return []sessions.TimelineEntry{
		{At: at, Grimoire: true, Kind: "session-started", Detail: "id"},
		{At: at.Add(time.Second), Kind: "prompt", Detail: "/grimoire:plan for " + key},
		{At: at.Add(2 * time.Second), Grimoire: true, Kind: "approved", Detail: "Planning: awaiting-approval → approved (by juan)"},
	}, nil
}
func (f *fakeSessions) LastLaunch(context.Context, environment.Environment, task.Task) (sessions.LaunchInfo, bool, error) {
	return sessions.LaunchInfo{Argv: []string{"/usr/local/bin/agent", "--session-id", "abc", "--add-dir", "/code/esm-api/.grimoire/tasks/X"}, Dir: "/wt/X", Env: []string{"GRIMOIRE_SESSION_ID=abc"}}, true, nil
}
func (f *fakeSessions) Shutdown() {
	if h := f.shutdownHold; h != nil {
		<-h
	}
	f.mu.Lock()
	f.shutdown = true
	f.mu.Unlock()
}
func (f *fakeSessions) Resize(s ports.Size) {
	f.mu.Lock()
	f.size = s
	f.mu.Unlock()
}
func (f *fakeSessions) SendKey(_ string, k ports.Key) {
	f.mu.Lock()
	f.keys = append(f.keys, k)
	f.mu.Unlock()
}
func (f *fakeSessions) Paste(_ string, text string) {
	f.mu.Lock()
	f.pastes = append(f.pastes, text)
	f.mu.Unlock()
}
func (f *fakeSessions) InsertReference(string, string, int, int) bool { return true }
func (f *fakeSessions) SetVisible(string)                             {}
func (f *fakeSessions) Render(id string, force bool) (sessions.Frame, bool) {
	f.mu.Lock()
	st := f.scroll
	f.mu.Unlock()
	return sessions.Frame{Content: "fake pty for " + id[:8] + "\n$ ", Cursor: ports.Cursor{X: 2, Y: 1, Visible: true}, Scroll: st}, true
}

func (f *fakeSessions) typed() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b []rune
	for _, k := range f.keys {
		if k.Text != "" {
			b = append(b, []rune(k.Text)...)
		}
	}
	return string(b)
}

func (f *fakeSessions) StartNew(ctx context.Context, env environment.Environment, t task.Task) (string, error) {
	f.mu.Lock()
	err := f.startNewErr
	f.mu.Unlock()
	if err != nil {
		return "", err
	}
	return f.Open(ctx, env, t)
}

// fakeTasks is an in-memory tui.Tasks sharing the task list with fakeSessions.
type fakeTasks struct{ s *fakeSessions }

func (f fakeTasks) List(context.Context, environment.Environment) ([]task.Task, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.s.lists++
	return append([]task.Task(nil), f.s.tasks...), nil
}
func (f fakeTasks) Preflight(ctx context.Context, _ environment.Environment, req tasks.PreflightRequest) tasks.Preflight {
	if h := f.s.preflightHold; h != nil {
		f.s.mu.Lock()
		f.s.preflightCtx = ctx
		f.s.mu.Unlock()
		select {
		case <-h:
		case <-ctx.Done():
		}
	}
	pf := tasks.Preflight{Key: req.Key, Checks: []tasks.Check{{Name: "Repository", OK: true, Detail: "/code/esm-api"}}}
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.s.preflightCalls++
	if f.s.preflightFails > 0 {
		f.s.preflightFails--
		pf.Checks[0] = tasks.Check{Name: "Repository", Detail: "/code/esm-api", Fix: "The repository is missing"}
		return pf
	}
	for _, tk := range f.s.tasks {
		if tk.Key == req.Key {
			pf.Existing = &tk
			pf.HasSessions = f.s.hasSessions
			return pf
		}
	}
	if f.s.badProject {
		pf.Checks = append(pf.Checks, tasks.Check{Name: "project.yaml", Detail: "invalid", Fix: "bad yaml"})
		return pf
	}
	pf.Branch = task.BranchName("feat/", req.Key, req.Title)
	pf.Checks = append(pf.Checks, tasks.Check{Name: "Branch", OK: true, Detail: "new branch " + pf.Branch})
	return pf
}

// CheckBranch rejects names containing "bad"; f.s.gate (when set) holds the
// result back so tests can observe the pending state.
func (f fakeTasks) CheckBranch(_ context.Context, _ environment.Environment, req tasks.PreflightRequest) tasks.Check {
	if g := f.s.gate; g != nil {
		<-g
	}
	if strings.Contains(req.Branch, "bad") {
		return tasks.Check{Name: "Branch", Detail: req.Branch, Fix: "invalid branch name"}
	}
	return tasks.Check{Name: "Branch", OK: true, Detail: "new branch " + req.Branch}
}
func (f fakeTasks) StartFromTicket(_ context.Context, _ environment.Environment, t ticket.Ticket, opts tasks.StartOptions) (task.Task, error) {
	if h := f.s.startHold; h != nil {
		<-h
	}
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.s.starts = append(f.s.starts, t.Key+"="+opts.Branch)
	for _, tk := range f.s.tasks {
		if tk.Key == t.Key {
			return tk, nil
		}
	}
	branch := task.BranchName("feat/", t.Key, t.Title)
	if opts.Branch != "" {
		branch = opts.Branch
	}
	tk := task.Task{Key: t.Key, Title: t.Title, Worktree: task.Worktree{Branch: branch}}
	f.s.tasks = append(f.s.tasks, tk)
	return tk, nil
}
func (f fakeTasks) CreateManual(ctx context.Context, env environment.Environment, title, desc string) (task.Task, error) {
	if h := f.s.startHold; h != nil {
		<-h
	}
	f.s.mu.Lock()
	err := f.s.createErr
	f.s.mu.Unlock()
	if err != nil {
		return task.Task{}, err
	}
	return f.StartFromTicket(ctx, env, ticket.Ticket{Key: "LOCAL-9", Title: title}, tasks.StartOptions{})
}
func (f fakeTasks) get(key string) task.Task {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	for _, t := range f.s.tasks {
		if t.Key == key {
			t.Worktree.Base, t.Worktree.Path = "origin/main", "/wt/"+key
			return t
		}
	}
	return task.Task{Key: key}
}
func (f fakeTasks) Context(_ context.Context, _ environment.Environment, key string) (tasks.Context, error) {
	return tasks.Context{Task: f.get(key), TaskDir: "/code/esm-api/.grimoire/tasks/" + key, TicketMD: "# " + key + "\n\nTicket body here.\n",
		Artifacts: []string{"plan.md", "ticket.md"}, Memory: []string{"/code/esm-api/.grimoire/memory/conventions.md"}}, nil
}
func (f fakeTasks) Changes(_ context.Context, _ environment.Environment, key string) (tasks.Changes, error) {
	return tasks.Changes{Task: f.get(key), Base: "origin/main",
		Files:  []ports.ChangedFile{{Path: "api/retry.go", Status: "M", Added: 1, Removed: 1, Kind: ports.KindFile}, {Path: "notes.txt", Status: "?", Added: 3, Kind: ports.KindFile}},
		Totals: tasks.ChangeTotals{Files: 2, Added: 4, Removed: 1},
		Branch: ports.BranchState{Exists: true, Unmerged: 2}}, nil
}
func (f fakeTasks) FileView(_ context.Context, _ environment.Environment, _ string, file ports.ChangedFile, _ ports.ViewMode) (ports.FileView, error) {
	return ports.FileView{Path: file.Path, Lines: []ports.FileLine{
		{Mark: ports.MarkSame, Old: 1, New: 1, Text: "package api"},
		{Mark: ports.MarkAdded, New: 2, Text: "// Retry retries."},
		{Mark: ports.MarkRemoved, Old: 2, Text: "old line"},
	}}, nil
}
func (f fakeTasks) PullRequest(context.Context, environment.Environment, string) (*ports.PullRequest, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	return f.s.pr, f.s.prErr
}
func (f fakeTasks) FinishInfo(_ context.Context, _ environment.Environment, key string) (tasks.FinishInfo, error) {
	info := tasks.FinishInfo{Task: f.get(key), WorktreeExists: true, Branch: ports.BranchState{Exists: true, Unmerged: 2}}
	if !f.s.noWorkflowState[key] {
		info.Task.Workflow = &workflow.TaskState{} // a task that started a stage has workflow state
	}
	for _, v := range f.s.LiveViews() {
		if v.TaskKey == key && v.State.Live() {
			info.LiveSession = v.ID
		}
	}
	return info, nil
}
func (f fakeTasks) Finish(_ context.Context, _ environment.Environment, key string, o tasks.FinishOptions) (string, error) {
	f.s.mu.Lock()
	defer f.s.mu.Unlock()
	f.s.finished = append(f.s.finished, o)
	for i := range f.s.tasks {
		if f.s.tasks[i].Key == key {
			f.s.tasks[i].Status = task.Done
		}
	}
	return "marked done, worktree removed, branch deleted", nil
}

type fakeTickets struct {
	mu       sync.Mutex
	list     tickets.List
	bound    []string
	source   string
	noOrigin bool // GitHub sources: the environment has no github.com origin
}

func newFakeTickets() *fakeTickets {
	return &fakeTickets{list: tickets.List{Source: "jira:work", Projects: []string{"ESM"}, Tickets: []ticket.Ticket{
		{Key: "ESM-123", Title: "Add retry policy", Status: "In Progress", Priority: "High", Type: "Story", Components: []string{"api"}},
		{Key: "ESM-130", Title: "Fix pagination bug", Status: "To Do", Priority: "Medium", Type: "Bug"},
	}}}
}
func (f *fakeTickets) Assigned(context.Context, environment.Environment, bool) tickets.List {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.list
}
func (f *fakeTickets) Get(_ context.Context, _ environment.Environment, key string) (ticket.Ticket, error) {
	for _, t := range f.list.Tickets {
		if t.Key == key {
			t.Description = "Description of " + key
			return t, nil
		}
	}
	return ticket.Ticket{}, ports.ErrTicketNotFound
}
func (f *fakeTickets) Binding(environment.Environment) (tickets.Binding, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return tickets.Binding{Source: f.source, Projects: f.bound}, nil
}
func (f *fakeTickets) Bind(_ environment.Environment, source string, projects []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.source, f.bound = source, projects
	return nil
}
func (f *fakeTickets) AutoBind(_ context.Context, _ environment.Environment, source string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !strings.HasPrefix(source, "github:") || f.source != "" {
		return false, nil
	}
	if f.noOrigin {
		return false, tickets.ErrNoGitHubOrigin
	}
	f.source, f.bound = source, []string{"JuanD0958/grimoire"}
	return true, nil
}
func (f *fakeTickets) AvailableProjects(_ context.Context, _ environment.Environment, source string) ([]ports.TrackerProject, error) {
	if strings.HasPrefix(source, "github:") {
		if f.noOrigin {
			return nil, tickets.ErrNoGitHubOrigin
		}
		return []ports.TrackerProject{{Key: "JuanD0958/grimoire", Name: "origin remote", Selected: true}}, nil
	}
	return []ports.TrackerProject{{Key: "ESM", Name: "Event Service"}, {Key: "WEB", Name: "Web"}}, nil
}

type fakeIntegrations struct {
	mu       sync.Mutex
	cfg      integration.Config
	imported bool
	ghErr    error // returned by AddGitHub/CheckGitHub when set
	jiraErr  error // returned by CheckJira when set
	linErr   error // returned by CheckLinear when set
	jiraN    int   // CheckJira calls
	removed  []string
	// ghHold blocks AddGitHub until it closes; with ghHonorCtx it also returns
	// ctx.Err() when the context is cancelled first (like a real network call).
	ghHold     chan struct{}
	ghHonorCtx bool
	ghCalls    int
}

func (f *fakeIntegrations) List(context.Context) (integration.Config, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cfg, nil
}
func (f *fakeIntegrations) AddJira(_ context.Context, id, site, email, token string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.cfg.PutJira(integration.Jira{ID: id, Site: "https://" + site, Email: email, TokenRef: integration.JiraTokenRef(id)})
	return "Ana", nil
}
func (f *fakeIntegrations) RotateJira(context.Context, string, string) (string, error) {
	return "Ana", nil
}
func (f *fakeIntegrations) RemoveJira(context.Context, string) error { return nil }
func (f *fakeIntegrations) jiraChecks() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.jiraN
}
func (f *fakeIntegrations) CheckJira(context.Context, string) (string, error) {
	f.mu.Lock()
	f.jiraN++
	f.mu.Unlock()
	if f.jiraErr != nil {
		return "", f.jiraErr
	}
	return "Ana", nil
}
func (f *fakeIntegrations) Legacy() (ports.LegacyJira, bool) {
	return ports.LegacyJira{Site: "https://acme.atlassian.net", Email: "ana@acme.com", HasToken: true}, true
}
func (f *fakeIntegrations) ImportLegacy(ctx context.Context, id string) (string, error) {
	f.mu.Lock()
	f.imported = true
	f.mu.Unlock()
	return f.AddJira(ctx, id, "acme.atlassian.net", "ana@acme.com", "x")
}
func (f *fakeIntegrations) OpenTokenPage() error { return nil }
func (f *fakeIntegrations) AddLinear(_ context.Context, id, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = f.cfg.PutLinear(integration.Linear{ID: id, TokenRef: integration.LinearTokenRef(id)})
	return "Ana", nil
}
func (f *fakeIntegrations) RotateLinear(context.Context, string, string) (string, error) {
	return "Ana", nil
}
func (f *fakeIntegrations) RemoveLinear(context.Context, string) error { return nil }
func (f *fakeIntegrations) CheckLinear(context.Context, string) (string, error) {
	if f.linErr != nil {
		return "", f.linErr
	}
	return "Ana", nil
}
func (f *fakeIntegrations) LegacyLinear() bool { return true }
func (f *fakeIntegrations) ImportLegacyLinear(ctx context.Context, id string) (string, error) {
	return f.AddLinear(ctx, id, "")
}
func (f *fakeIntegrations) OpenLinearKeyPage() error { return nil }
func (f *fakeIntegrations) AddGitHub(ctx context.Context, id string) (string, error) {
	f.mu.Lock()
	f.ghCalls++
	hold, honor := f.ghHold, f.ghHonorCtx
	f.mu.Unlock()
	if hold != nil {
		if honor {
			select {
			case <-hold:
			case <-ctx.Done():
				return "", ctx.Err()
			}
		} else {
			<-hold
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ghErr != nil {
		return "", f.ghErr
	}
	_ = f.cfg.PutGitHub(integration.GitHub{ID: id})
	return "octocat", nil
}
func (f *fakeIntegrations) RemoveGitHub(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, "github:"+id)
	return f.cfg.RemoveGitHub(id)
}
func (f *fakeIntegrations) CheckGitHub(context.Context, string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.ghErr != nil {
		return "", f.ghErr
	}
	return "octocat", nil
}

// fakeWorkflows runs the real domain state machine in memory.
type fakeWorkflows struct {
	choice        *workflows.Choice // when set, Suggest returns it
	forTaskCalls  int
	scaffolded    []string // ids passed to ScaffoldOverride
	selected      []string
	updates       []ports.BuiltinStatus
	updated       []string
	evidence      map[string][]workflow.EvidenceRequest
	mu            sync.Mutex
	eff           workflow.Effective
	state         map[string]*workflow.TaskState
	approved      []string
	approveErr    error
	approveOpts   []workflows.ApproveOptions
	review        workflows.DraftReview
	auditReview   workflows.AuditReview
	staleOnce     *workflows.DraftReview // set: the next ApproveStage fails with ErrHashMismatch and review becomes this
	approveNotice string
	approveOffer  string              // workflows.ApproveResult.OfferRescore
	list          []workflows.Summary // overrides the default List result
	selectErr     error               // Select fails with it
	skipped       []string            // stage ids passed to Skip
	adopted       int                 // Adopt calls
	changed       bool                // ForTask reports the workflow changed
	overridden    map[string]string   // id → path of the override ScaffoldOverride created
	scaffoldErr   error               // ScaffoldOverride fails with it
	reverseAfter  bool                // List reverses its order once an override exists
}

func newFakeWorkflows() *fakeWorkflows {
	e, err := workflow.Resolve(&workflow.Loaded{Def: workflow.Def{ID: "software-development", Name: "Software Development"}, Stages: []workflow.Stage{
		{ID: "research", Name: "Research", Skill: "research", Outputs: []string{"research.md"}},
		{ID: "planning", Name: "Planning", Skill: "plan", DependsOn: []workflow.Dependency{{Stage: "research"}}, Outputs: []string{"plan.md"}, Approval: workflow.ApprovalAfter},
		{ID: "implementation", Name: "Implementation", Skill: "implement-plan", DependsOn: []workflow.Dependency{{Stage: "planning", Requires: workflow.RequiresApproved}}, Outputs: []string{"implementation.md"}},
	}}, nil)
	if err != nil {
		panic(err)
	}
	return &fakeWorkflows{eff: e, state: map[string]*workflow.TaskState{}}
}

func (f *fakeWorkflows) st(key string) *workflow.TaskState {
	if _, ok := f.state[key]; !ok {
		s := workflow.NewTaskState(f.eff)
		f.state[key] = &s
	}
	return f.state[key]
}

// summaries is the List result: the configured rows with the overrides that
// ScaffoldOverride created applied, as the real service reports them.
func (f *fakeWorkflows) summaries() []workflows.Summary {
	f.mu.Lock()
	defer f.mu.Unlock()
	list := f.list
	if list == nil {
		list = []workflows.Summary{{ID: f.eff.ID, Name: f.eff.Name, Source: workflow.Global, Default: true}}
	}
	out := append([]workflows.Summary(nil), list...)
	for i, s := range out {
		if p, ok := f.overridden[s.ID]; ok {
			out[i].Source, out[i].Overridden, out[i].OverridePath = workflow.Local, true, p
		}
	}
	if f.reverseAfter && len(f.overridden) > 0 {
		slices.Reverse(out)
	}
	return out
}

func (f *fakeWorkflows) List(context.Context, environment.Environment) ([]workflows.Summary, error) {
	return f.summaries(), nil
}
func (f *fakeWorkflows) Resolve(_ context.Context, _ environment.Environment, id string) (workflow.Effective, error) {
	if id == workflow.CreatorID { // the protected built-in, read-only
		e := f.eff
		e.ID, e.Name, e.Source = id, "Workflow creator", workflow.Protected
		return e, nil
	}
	for _, l := range f.summaries() { // a repo-defined workflow resolves with the local source
		if l.ID == id && l.Source == workflow.Local {
			e := f.eff
			e.Source = workflow.Local
			return e, nil
		}
	}
	return f.eff, nil
}
func (f *fakeWorkflows) ScaffoldOverride(_ context.Context, _ environment.Environment, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.scaffolded = append(f.scaffolded, id)
	if f.scaffoldErr != nil {
		return "", f.scaffoldErr
	}
	p := "/code/esm-api/.grimoire/workflows/" + id + "/workflow.yaml"
	if f.overridden == nil {
		f.overridden = map[string]string{}
	}
	f.overridden[id] = p
	return p, nil
}
func (f *fakeWorkflows) ForTask(_ context.Context, _ environment.Environment, key string) (workflows.TaskView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forTaskCalls++
	// Deep copy: the real service reloads task.yaml on every call.
	src := f.st(key)
	cp := workflow.TaskState{ID: src.ID, ResolvedHash: src.ResolvedHash, Stages: map[string]*workflow.StageStatus{}}
	for id, s := range src.Stages {
		c := *s
		cp.Stages[id] = &c
	}
	return workflows.TaskView{Workflow: f.eff, State: cp, Evidence: f.evidence[key], Changed: f.changed}, nil
}
func (f *fakeWorkflows) Waiting(_ context.Context, _ environment.Environment, keys []string) map[string][]workflow.EvidenceRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]workflow.EvidenceRequest{}
	for _, k := range keys {
		if open := workflow.OpenEvidence(f.evidence[k]); len(open) > 0 {
			out[k] = open
		}
	}
	return out
}
func (f *fakeWorkflows) Adopt(context.Context, environment.Environment, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.adopted++
	return nil
}
func (f *fakeWorkflows) OnPrompt(context.Context, environment.Environment, string, string) (bool, error) {
	return false, nil
}
func (f *fakeWorkflows) ScanArtifacts(context.Context, environment.Environment, string) ([]string, error) {
	return nil, nil
}
func (f *fakeWorkflows) ReviewDraft(context.Context, environment.Environment, string) (workflows.DraftReview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.review, nil
}

func (f *fakeWorkflows) ReviewAudit(context.Context, environment.Environment, string) (workflows.AuditReview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.auditReview, nil
}

func (f *fakeWorkflows) ApproveStage(_ context.Context, _ environment.Environment, key, stage string, opts workflows.ApproveOptions) (workflows.ApproveResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.approved = append(f.approved, stage)
	f.approveOpts = append(f.approveOpts, opts)
	if f.staleOnce != nil { // the draft changed after it was shown: refuse once and show the new review
		next := *f.staleOnce
		f.staleOnce, f.review = nil, next
		return workflows.ApproveResult{}, workflows.ErrHashMismatch
	}
	if f.approveErr != nil {
		return workflows.ApproveResult{}, f.approveErr
	}
	return workflows.ApproveResult{Notice: f.approveNotice, OfferRescore: f.approveOffer}, f.st(key).Approve(f.eff, stage, "me", time.Now(), "sha")
}
func (f *fakeWorkflows) Reject(context.Context, environment.Environment, string, string, string) error {
	return nil
}
func (f *fakeWorkflows) Skip(_ context.Context, _ environment.Environment, _, stage string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.skipped = append(f.skipped, stage)
	return nil
}
func (f *fakeWorkflows) Next(_ context.Context, _ environment.Environment, key string) (workflow.Stage, bool, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ready, why, _ := f.st(key).Next(f.eff)
	return s, ready, why, nil
}
func (f *fakeWorkflows) Suggest(_ context.Context, _ environment.Environment, _ string, issueType string) workflows.Choice {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.choice != nil {
		return *f.choice
	}
	sug := "software-development"
	if issueType == "Bug" {
		sug = "bug-fix"
	}
	return workflows.Choice{Suggested: sug, Options: []string{"bug-fix", "software-development", "technical-investigation"}}
}
func (f *fakeWorkflows) Select(_ context.Context, _ environment.Environment, key, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.selectErr != nil {
		return f.selectErr
	}
	f.selected = append(f.selected, key+"="+id)
	return nil
}
func (f *fakeWorkflows) BuiltinUpdates(context.Context) ([]ports.BuiltinStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ports.BuiltinStatus(nil), f.updates...), nil
}
func (f *fakeWorkflows) UpdateBuiltin(_ context.Context, id string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updated = append(f.updated, id)
	f.updates = nil
	return "/home/.grimoire/workflows/.backup/" + id + "-1", nil
}
func (f *fakeWorkflows) Artifact(_ context.Context, _ environment.Environment, _ string, name string) (string, error) {
	return "# " + name + "\n\nArtifact body for " + name + ".\n", nil
}

// fakeAuditor records audit starts and makes a task like the real service.
type fakeAuditor struct {
	tasks    fakeTasks
	mu       sync.Mutex
	ids      []string
	rescored []string
	err      error
}

func (f *fakeAuditor) Rescore(ctx context.Context, env environment.Environment, id string) (task.Task, error) {
	f.mu.Lock()
	f.rescored = append(f.rescored, id)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return task.Task{}, err
	}
	return f.tasks.CreateManual(ctx, env, "Re-score workflow: "+id, "")
}

func (f *fakeAuditor) rescoreStarted() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.rescored...)
}

func (f *fakeAuditor) Start(ctx context.Context, env environment.Environment, id string) (task.Task, error) {
	f.mu.Lock()
	f.ids = append(f.ids, id)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return task.Task{}, err
	}
	return f.tasks.CreateManual(ctx, env, "Audit workflow: "+id, "")
}

func (f *fakeAuditor) started() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.ids...)
}

// fakeCreator records creator starts and makes a task like the real service.
type fakeCreator struct {
	tasks fakeTasks
	mu    sync.Mutex
	reqs  []workflow.CreatorRequest
	err   error
}

func (f *fakeCreator) Start(ctx context.Context, env environment.Environment, req workflow.CreatorRequest) (task.Task, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return task.Task{}, err
	}
	title := "New workflow"
	if req.Mode == workflow.CreatorEdit {
		title = "Edit workflow: " + req.Workflow
	}
	return f.tasks.CreateManual(ctx, env, title, "")
}

func (f *fakeCreator) requests() []workflow.CreatorRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]workflow.CreatorRequest(nil), f.reqs...)
}
