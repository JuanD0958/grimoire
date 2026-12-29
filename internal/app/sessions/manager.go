// Package sessions implements the SessionManager: spawn, attach, switch,
// terminate, and resume runtime sessions hosted in PTYs (M2).
package sessions

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Deps are the ports the manager uses.
type Deps struct {
	Runtime   ports.SessionRuntime
	Host      ports.ProcessHost
	Terminals ports.TerminalFactory
	Tasks     ports.TaskStore
	Sessions  ports.SessionStore
	Events    ports.EventLog
	// Workflows gives the task's effective workflow at launch (nil = no skills).
	Workflows WorkflowProvider
	// Memory lists the environment's memory files (nil = none offered).
	Memory MemorySource
	// Specs locates the living specs for a task (nil = none offered).
	Specs SpecsSource
	Now   func() time.Time
	NewID func() string
	Log   *slog.Logger
}

// WorkflowProvider resolves a task's effective workflow.
type WorkflowProvider interface {
	Effective(ctx context.Context, env environment.Environment, key string) (*workflow.Effective, error)
}

// MemorySource lists an environment's memory files.
type MemorySource interface {
	MemoryFiles(repo string) ([]string, error)
}

// SpecsSource resolves where a task's session finds the living specs. It
// creates the private specs folder if missing.
type SpecsSource interface {
	SpecsAccess(repo, worktree string) (ports.SpecsAccess, error)
}

// GatesFile is the runtime file the hook bridge reads to gate skills.
const GatesFile = "gates.json"

// LaunchFile records how a session was launched (Context tab transparency).
const LaunchFile = "launch.json"

// LaunchInfo is the content of LaunchFile. Env holds only GRIMOIRE_*
// variables (never the inherited environment).
type LaunchInfo struct {
	At     time.Time `json:"at"`
	Resume bool      `json:"resume"`
	Argv   []string  `json:"argv"`
	Dir    string    `json:"dir"`
	Env    []string  `json:"env"`
}

func grimoireEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		if strings.HasPrefix(kv, "GRIMOIRE_") {
			out = append(out, kv)
		}
	}
	return out
}

// sessionEnv is the Grimoire environment every session gets. GRIMOIRE_BIN is
// the absolute path of the running binary, so stage instructions can call
// `grimoire workflow lint` even when the binary is not on the session's PATH.
func (m *Manager) sessionEnv(sessionID, taskDir, envID string) []string {
	env := []string{
		"GRIMOIRE_SESSION_ID=" + sessionID,
		"GRIMOIRE_TASK_DIR=" + taskDir,
		"GRIMOIRE_ENV_ID=" + envID,
		"GRIMOIRE_HOME=" + m.cfg.HomeDir,
	}
	if len(m.cfg.HookCommand) > 0 && m.cfg.HookCommand[0] != "" {
		env = append(env, "GRIMOIRE_BIN="+m.cfg.HookCommand[0])
	}
	return env
}

// Gates is the content of GatesFile.
type Gates struct {
	TaskDir string                   `json:"task_dir"`
	Gates   map[string]workflow.Gate `json:"gates"`
}

// TaskEvent is a hook event attributed to its task.
type TaskEvent struct {
	Env   environment.Environment
	Task  string
	Event session.Event
}

// Config holds settings-derived values.
type Config struct {
	HookCommand      []string // absolute grimoire binary + "hook"
	ProtectedPaths   []string // e.g. ~/.grimoire/secrets.yaml
	ExtraArgs        []string
	TerminateTimeout time.Duration
	HomeDir          string // GRIMOIRE_HOME passed to sessions (hook bridge)
}

// Notice tells the UI something happened in the background.
type Notice struct {
	Exited    string // session id that exited ("" for output)
	Output    bool
	Canceled  bool
	SessionID string
}

// View is a read-only snapshot of a session for the UI.
type View struct {
	ID        string
	EnvID     string
	TaskKey   string
	TaskTitle string
	Branch    string
	State     session.ProcessState
	Activity  session.Activity
	Live      bool // process attached in this Grimoire run (running or just ended)
	Unseen    bool
	ExitCode  *int
	Title     string
	StartedAt time.Time
	// WorkflowHash is the workflow the session's skills were generated from.
	WorkflowHash string
}

// ErrNoSession is returned for unknown session ids.
var ErrNoSession = errors.New("no such live session")

type live struct {
	env  environment.Environment
	task task.Task
	sess session.Session // guarded by Manager.mu
	proc ports.Process
	term ports.Terminal

	activity    session.Activity // guarded by Manager.mu
	wfHash      string
	lastPersist time.Time // guarded by Manager.mu
	firstOutput atomic.Bool
	dirty       atomic.Bool
	unseen      atomic.Bool
	ended       atomic.Bool
	killing     atomic.Bool
	done        chan struct{}
}

// Manager hosts live sessions.
type Manager struct {
	d   Deps
	cfg Config

	mu      sync.Mutex
	live    map[string]*live
	order   []string
	size    ports.Size
	visible string

	output chan struct{} // coalesced "some session produced output"
	exits  chan string
}

// New builds a Manager.
func New(d Deps, cfg Config) *Manager {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.NewID == nil {
		d.NewID = NewUUID
	}
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if cfg.TerminateTimeout <= 0 {
		cfg.TerminateTimeout = 5 * time.Second
	}
	return &Manager{
		d: d, cfg: cfg,
		live:   map[string]*live{},
		size:   ports.Size{Cols: 80, Rows: 24},
		output: make(chan struct{}, 1),
		exits:  make(chan string, 64),
	}
}

// NewUUID returns a random (v4) lowercase UUID.
func NewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// WaitNotice blocks until a session produces output or exits.
func (m *Manager) WaitNotice(ctx context.Context) Notice {
	select {
	case id := <-m.exits:
		return Notice{Exited: id, SessionID: id}
	case <-m.output:
		return Notice{Output: true}
	case <-ctx.Done():
		return Notice{Canceled: true}
	}
}

func (m *Manager) signalOutput() {
	select {
	case m.output <- struct{}{}:
	default:
	}
}

// ---------------------------------------------------------------- lifecycle

// LiveFor returns the live (not ended) session id for a task, if any.
func (m *Manager) LiveFor(envID, key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, id := range m.order {
		l := m.live[id]
		if l.env.ID == envID && l.task.Key == key && !l.ended.Load() {
			return id, true
		}
	}
	return "", false
}

// Open attaches to the task's live session, or resumes its latest session,
// or starts a new one. At most one live session per task (Q-04).
func (m *Manager) Open(ctx context.Context, env environment.Environment, t task.Task) (string, error) {
	if id, ok := m.LiveFor(env.ID, t.Key); ok {
		return id, nil
	}
	prev, err := m.d.Sessions.ListSessions(env.Path, t.Key)
	if err != nil {
		return "", err
	}
	if len(prev) > 0 {
		return m.Resume(ctx, env, t, prev[0])
	}
	return m.StartNew(ctx, env, t)
}

// StartNew starts a fresh session for t.
func (m *Manager) StartNew(ctx context.Context, env environment.Environment, t task.Task) (string, error) {
	if id, ok := m.LiveFor(env.ID, t.Key); ok {
		return id, fmt.Errorf("task %s already has a live session", t.Key)
	}
	now := m.d.Now().UTC()
	s := session.Session{
		Version:      session.Version,
		ID:           m.d.NewID(),
		Task:         t.Key,
		Runtime:      m.d.Runtime.Name(),
		Cwd:          t.Worktree.Path,
		StartedAt:    now.Truncate(time.Second),
		ProcessState: session.Starting,
	}
	return s.ID, m.spawn(ctx, env, t, s, false)
}

// Resume restarts a previous session's conversation with the same id.
func (m *Manager) Resume(ctx context.Context, env environment.Environment, t task.Task, s session.Session) (string, error) {
	if id, ok := m.LiveFor(env.ID, t.Key); ok {
		return id, nil
	}
	m.mu.Lock()
	if old, ok := m.live[s.ID]; ok && old.ended.Load() {
		m.removeLocked(s.ID)
	}
	m.mu.Unlock()
	s.ProcessState = session.Starting
	s.EndedAt, s.ExitCode = nil, nil
	return s.ID, m.spawn(ctx, env, t, s, true)
}

// stageOf looks a stage up in a possibly nil effective workflow.
func stageOf(wf *workflow.Effective, id string) (workflow.Stage, bool) {
	if wf == nil {
		return workflow.Stage{}, false
	}
	return wf.Stage(id)
}

func (m *Manager) spawn(ctx context.Context, env environment.Environment, t task.Task, s session.Session, resume bool) error {
	rtDir, err := m.d.Events.RuntimeDir(s.ID)
	if err != nil {
		return err
	}
	taskDir, err := m.d.Tasks.TaskDir(env.Path, t.Key)
	if err != nil {
		return err
	}
	if info, err := m.d.Runtime.Detect(ctx); err == nil {
		s.RuntimeVersion = info.Version
	}
	var wf *workflow.Effective
	if m.d.Workflows != nil {
		if wf, err = m.d.Workflows.Effective(ctx, env, t.Key); err != nil {
			m.d.Log.Warn("workflow", "task", t.Key, "err", err)
			wf = nil // still launch; skills just won't be available
		}
	}
	var memory []string
	if m.d.Memory != nil {
		if memory, err = m.d.Memory.MemoryFiles(env.Path); err != nil {
			m.d.Log.Warn("memory files", "env", env.ID, "err", err)
		}
	}
	// Living specs are offered only where the workflow can use them: a
	// workflow without an archive stage (bug-fix, triage, …) gets no extra
	// directory and no specs lines in its task context (ADR-0015).
	var specs ports.SpecsAccess
	if _, hasArchive := stageOf(wf, workflow.ArchiveStageID); m.d.Specs != nil && hasArchive {
		if specs, err = m.d.Specs.SpecsAccess(env.Path, t.Worktree.Path); err != nil {
			m.d.Log.Warn("specs access", "env", env.ID, "err", err)
			specs = ports.SpecsAccess{} // launch anyway; living specs just won't be offered
		}
	}
	gates := Gates{TaskDir: taskDir, Gates: map[string]workflow.Gate{}}
	if wf != nil {
		gates.Gates = workflow.Gates(*wf)
	}
	gatesJSON, _ := json.Marshal(gates)
	if err := m.d.Events.WriteFile(s.ID, GatesFile, gatesJSON); err != nil {
		return err
	}
	spec, err := m.d.Runtime.Launch(ctx, ports.LaunchRequest{
		Workflow:  wf,
		SessionID: s.ID, Resume: resume,
		EnvID: env.ID, TaskKey: t.Key, TaskTitle: t.Title, TaskDir: taskDir,
		Worktree: t.Worktree.Path, Branch: t.Worktree.Branch,
		RuntimeDir: rtDir, HookCommand: m.cfg.HookCommand,
		ProtectedPaths: m.cfg.ProtectedPaths, ExtraArgs: m.cfg.ExtraArgs,
		MemoryFiles: memory, Specs: specs,
		Env: m.sessionEnv(s.ID, taskDir, env.ID),
	})
	if err != nil {
		return err
	}
	launchJSON, _ := json.MarshalIndent(LaunchInfo{
		At: m.d.Now().UTC().Truncate(time.Second), Resume: resume,
		Argv: spec.Argv, Dir: spec.Dir, Env: grimoireEnv(spec.Env),
	}, "", "  ")
	if err := m.d.Events.WriteFile(s.ID, LaunchFile, launchJSON); err != nil {
		m.d.Log.Warn("launch file", "id", s.ID, "err", err)
	}
	if resume {
		m.d.Events.SkipExisting(s.ID)
	}
	m.mu.Lock()
	size := m.size
	m.mu.Unlock()

	if err := m.d.Sessions.SaveSession(env.Path, s); err != nil {
		return err
	}
	proc, err := m.d.Host.Start(spec, size)
	if err != nil {
		now := m.d.Now().UTC()
		s.Ended(now, -1, false)
		_ = m.d.Sessions.SaveSession(env.Path, s)
		return fmt.Errorf("start %s: %w", spec.Argv[0], err)
	}
	l := &live{
		env: env, task: t, sess: s, proc: proc,
		term:     m.d.Terminals.NewTerminal(size),
		activity: session.Unknown,
		done:     make(chan struct{}),
	}
	if wf != nil {
		l.wfHash = wf.Hash
	}
	// The caller's t can predate changes made since it was read (e.g. the
	// workflow picked before the start), so update only the fields owned
	// here on a fresh copy. If it can't be read, skip the save rather than
	// overwrite task.yaml with a possibly stale struct.
	if fresh, err := m.d.Tasks.GetTask(env.Path, t.Key); err != nil {
		m.d.Log.Warn("reload task", "task", t.Key, "err", err)
	} else {
		t = fresh
		t.LastSession = s.ID
		t.Status = task.Active
		if err := m.d.Tasks.SaveTask(env.Path, t); err != nil {
			m.d.Log.Warn("save task", "task", t.Key, "err", err)
		}
	}
	l.task = t

	m.mu.Lock()
	m.live[s.ID] = l
	m.order = append(m.order, s.ID)
	m.mu.Unlock()

	kind := task.ActSessionStarted
	if resume {
		kind = task.ActSessionResumed
	}
	m.record(env, t.Key, kind, s.ID)
	m.d.Log.Info("session started", "id", s.ID, "task", t.Key, "resume", resume, "pid", proc.Pid())
	m.pump(l)
	return nil
}

// pump wires one session's goroutines:
//
//	PTY → terminal (read loop) · terminal responses → queue → PTY · wait.
//
// The response queue is unbounded so the emulator's unbuffered pipe never
// waits on the child, which keeps key encoding under the terminal lock safe.
func (m *Manager) pump(l *live) {
	q := newByteQueue()
	go func() { // emulator responses → queue
		buf := make([]byte, 4096)
		for {
			n, err := l.term.Responses().Read(buf)
			if n > 0 {
				q.push(buf[:n])
			}
			if err != nil {
				q.close()
				return
			}
		}
	}()
	go func() { // queue → PTY
		for {
			b, ok := q.pop()
			if !ok {
				return
			}
			if _, err := l.proc.Write(b); err != nil {
				q.close()
				return
			}
		}
	}()
	readDone := make(chan struct{})
	go func() { // PTY → emulator
		defer close(readDone)
		buf := make([]byte, 32*1024)
		for {
			n, err := l.proc.Read(buf)
			if n > 0 {
				_, _ = l.term.Write(buf[:n])
				l.firstOutput.Store(true)
				l.dirty.Store(true)
				m.mu.Lock()
				visible := m.visible == l.sess.ID
				m.mu.Unlock()
				if !visible {
					l.unseen.Store(true)
				}
				m.signalOutput()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() { // exit
		code, err := l.proc.Wait()
		if err != nil {
			m.d.Log.Warn("wait", "id", l.sess.ID, "err", err)
		}
		select { // let the reader drain the final screen
		case <-readDone:
		case <-time.After(500 * time.Millisecond):
		}
		_ = l.proc.Close()
		q.close()
		now := m.d.Now().UTC()
		m.mu.Lock()
		l.sess.Ended(now, code, l.killing.Load())
		s := l.sess
		m.mu.Unlock()
		// Persist before flagging ended, so "not live" implies "saved".
		if err := m.d.Sessions.SaveSession(l.env.Path, s); err != nil {
			m.d.Log.Warn("save session", "id", s.ID, "err", err)
		}
		m.record(l.env, l.task.Key, task.ActSessionEnded, fmt.Sprintf("%s · code %d", s.ID, code))
		l.ended.Store(true)
		l.dirty.Store(true)
		m.d.Log.Info("session ended", "id", s.ID, "code", code, "state", s.ProcessState)
		close(l.done)
		select {
		case m.exits <- s.ID:
		default:
		}
	}()
}

// Terminate gracefully stops a session: SIGHUP, then SIGTERM, then SIGKILL,
// each after TerminateTimeout, to the whole process group. It blocks until
// the process is gone, so call it from a tea.Cmd.
func (m *Manager) Terminate(id string) error {
	m.mu.Lock()
	l, ok := m.live[id]
	m.mu.Unlock()
	if !ok {
		return ErrNoSession
	}
	m.stop(l)
	return nil
}

func (m *Manager) stop(l *live) {
	if l.ended.Load() {
		return
	}
	l.killing.Store(true)
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM, syscall.SIGKILL} {
		_ = l.proc.Signal(sig)
		select {
		case <-l.done:
			return
		case <-time.After(m.cfg.TerminateTimeout):
		}
	}
	<-l.done
}

// LiveCount returns the number of running sessions.
func (m *Manager) LiveCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, l := range m.live {
		if !l.ended.Load() {
			n++
		}
	}
	return n
}

// Shutdown terminates every live session in parallel and marks them
// suspended so they can be resumed next time (journey J4).
func (m *Manager) Shutdown() {
	m.mu.Lock()
	var running []*live
	for _, l := range m.live {
		if !l.ended.Load() {
			running = append(running, l)
		}
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, l := range running {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.stop(l)
			m.mu.Lock()
			l.sess.Suspend(m.d.Now().UTC())
			s := l.sess
			m.mu.Unlock()
			if err := m.d.Sessions.SaveSession(l.env.Path, s); err != nil {
				m.d.Log.Warn("save session", "id", s.ID, "err", err)
			}
		}()
	}
	wg.Wait()
	m.mu.Lock()
	for _, l := range m.live {
		_ = l.term.Close()
	}
	m.mu.Unlock()
}

// Recover marks sessions left live by a previous crash as suspended. Safe
// because the single-instance lock guarantees no other Grimoire owns them,
// and children die with the PTY when their Grimoire exits.
func (m *Manager) Recover(ctx context.Context, envs []environment.Environment) (int, error) {
	n := 0
	var errs []error
	for _, env := range envs {
		tasks, err := m.d.Tasks.ListTasks(env.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, t := range tasks {
			ss, err := m.d.Sessions.ListSessions(env.Path, t.Key)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			for _, s := range ss {
				if s.ProcessState.Live() {
					s.Suspend(m.d.Now().UTC())
					if err := m.d.Sessions.SaveSession(env.Path, s); err != nil {
						errs = append(errs, err)
						continue
					}
					n++
				}
			}
		}
	}
	return n, errors.Join(errs...)
}

// Dismiss forgets an ended session's screen (its YAML stays).
func (m *Manager) Dismiss(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l, ok := m.live[id]; ok && l.ended.Load() {
		m.removeLocked(id)
	}
}

func (m *Manager) removeLocked(id string) {
	if l, ok := m.live[id]; ok {
		_ = l.term.Close()
	}
	delete(m.live, id)
	for i, x := range m.order {
		if x == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
}

// ---------------------------------------------------------------- I/O routing

// Resize sets the terminal pane size for every session, visible or not, so
// switching never triggers a reflow.
func (m *Manager) Resize(size ports.Size) {
	if size.Cols < 1 || size.Rows < 1 {
		return
	}
	m.mu.Lock()
	if size == m.size {
		m.mu.Unlock()
		return
	}
	m.size = size
	ls := make([]*live, 0, len(m.live))
	for _, l := range m.live {
		ls = append(ls, l)
	}
	m.mu.Unlock()
	for _, l := range ls {
		if !l.ended.Load() {
			_ = l.proc.Resize(size)
		}
		l.term.Resize(size)
		l.dirty.Store(true)
	}
}

func (m *Manager) get(id string) (*live, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.live[id]
	return l, ok
}

// SendKey forwards a key to a running session.
func (m *Manager) SendKey(id string, k ports.Key) {
	if l, ok := m.get(id); ok && !l.ended.Load() {
		l.term.SendKey(k)
	}
}

// Paste forwards pasted text to a running session.
func (m *Manager) Paste(id, text string) {
	if l, ok := m.get(id); ok && !l.ended.Load() {
		l.term.Paste(text)
	}
}

// InsertReference puts the runtime's reference to path (relative to the
// session's cwd; its lines from..to when from > 0) into id's prompt, followed
// by a space, without submitting it. It is a paste: typed key by key, the
// reference could open the runtime's completion popup. It sends nothing and
// returns false when the runtime can't reference path safely.
func (m *Manager) InsertReference(id, path string, from, to int) bool {
	ref, ok := m.d.Runtime.FileReference(path, from, to)
	if !ok {
		return false
	}
	m.Paste(id, ref+" ")
	return true
}

// SetVisible marks id as the session on screen (clears its unseen badge).
func (m *Manager) SetVisible(id string) {
	m.mu.Lock()
	m.visible = id
	l, ok := m.live[id]
	m.mu.Unlock()
	if ok {
		l.unseen.Store(false)
		l.dirty.Store(true)
	}
}

// Frame is a rendered terminal screen.
type Frame struct {
	Content string
	Cursor  ports.Cursor
	Title   string
	Scroll  ports.ScrollState
}

// Render returns the screen of id if it changed since the last call (or
// force is set), skipping frames inside a synchronized update.
func (m *Manager) Render(id string, force bool) (Frame, bool) {
	l, ok := m.get(id)
	if !ok {
		return Frame{}, false
	}
	if !force && (l.term.InSyncFrame() || !l.dirty.Load()) {
		return Frame{}, false
	}
	l.dirty.Store(false)
	return Frame{Content: l.term.Render(), Cursor: l.term.Cursor(), Title: l.term.Title(), Scroll: l.term.Scroll()}, true
}

// RenderScrolled renders a session moved up by offset scrollback lines
// (programs that don't scroll themselves).
func (m *Manager) RenderScrolled(id string, offset int) (string, bool) {
	l, ok := m.get(id)
	if !ok {
		return "", false
	}
	return l.term.RenderScrolled(offset), true
}

// SendWheel forwards a wheel event at pane cell (x, y) to a running session
// that enabled mouse reporting.
func (m *Manager) SendWheel(id string, x, y int, up bool) {
	if l, ok := m.get(id); ok && !l.ended.Load() {
		l.term.SendWheel(x, y, up)
	}
}

// Dirty reports whether id has unrendered output.
func (m *Manager) Dirty(id string) bool {
	l, ok := m.get(id)
	return ok && l.dirty.Load()
}

// ---------------------------------------------------------------- activity

// Poll reads new hook events for live sessions, updates activity, and
// persists state changes (last_activity_at at most every 5 s). It returns
// the events, attributed to their tasks, so the workflow engine can react.
func (m *Manager) Poll() []TaskEvent {
	m.mu.Lock()
	ls := make([]*live, 0, len(m.live))
	for _, l := range m.live {
		if !l.ended.Load() {
			ls = append(ls, l)
		}
	}
	m.mu.Unlock()

	var events []TaskEvent
	changed := false
	now := m.d.Now().UTC()
	for _, l := range ls {
		lines, err := m.d.Events.ReadNew(l.sess.ID)
		if err != nil {
			m.d.Log.Warn("read events", "id", l.sess.ID, "err", err)
		}
		m.mu.Lock()
		persist := false
		if l.sess.ProcessState == session.Starting && l.firstOutput.Load() {
			l.sess.ProcessState = session.Running
			persist, changed = true, true
		}
		for _, line := range lines {
			ev, ok := m.d.Runtime.ParseHookEvent(line.Hook, line.Payload)
			if !ok {
				continue
			}
			if !line.At.IsZero() {
				ev.At = line.At
			}
			events = append(events, TaskEvent{Env: l.env, Task: l.task.Key, Event: ev})
			if a, ok := session.ActivityAfter(ev.Kind); ok && a != l.activity {
				l.activity = a
				changed = true
			}
			t := now
			l.sess.LastActivityAt = &t
			if now.Sub(l.lastPersist) >= 5*time.Second {
				persist = true
			}
		}
		var s session.Session
		if persist {
			l.lastPersist = now
			s = l.sess
		}
		m.mu.Unlock()
		if persist {
			if err := m.d.Sessions.SaveSession(l.env.Path, s); err != nil {
				m.d.Log.Warn("save session", "id", s.ID, "err", err)
			}
		}
	}
	_ = changed
	return events
}

// ---------------------------------------------------------------- views

// LiveViews returns views of sessions attached in this run, in start order.
// No I/O: safe to call from the UI's Update.
func (m *Manager) LiveViews() []View {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]View, 0, len(m.order))
	for _, id := range m.order {
		l := m.live[id]
		v := view(l.env.ID, l.task, l.sess)
		v.Activity = l.activity
		v.Live = true
		v.Unseen = l.unseen.Load()
		v.Title = l.term.Title()
		v.WorkflowHash = l.wfHash
		out = append(out, v)
	}
	return out
}

// History returns every persisted session in env that isn't attached in this
// run (suspended, exited, crashed), newest first. Does I/O.
func (m *Manager) History(ctx context.Context, env environment.Environment) ([]View, error) {
	tasks, err := m.d.Tasks.ListTasks(env.Path)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	attached := make(map[string]bool, len(m.live))
	for id := range m.live {
		attached[id] = true
	}
	m.mu.Unlock()
	var out []View
	for _, t := range tasks {
		ss, err := m.d.Sessions.ListSessions(env.Path, t.Key)
		if err != nil {
			return nil, err
		}
		for _, s := range ss {
			if !attached[s.ID] {
				v := view(env.ID, t, s)
				v.Activity = session.Unknown
				out = append(out, v)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	return out, nil
}

func view(envID string, t task.Task, s session.Session) View {
	return View{
		ID: s.ID, EnvID: envID, TaskKey: t.Key, TaskTitle: t.Title, Branch: t.Worktree.Branch,
		State: s.ProcessState, ExitCode: s.ExitCode, StartedAt: s.StartedAt,
	}
}

// Lookup returns the task and stored session for a history entry.
func (m *Manager) Lookup(ctx context.Context, env environment.Environment, key, id string) (task.Task, session.Session, error) {
	t, err := m.d.Tasks.GetTask(env.Path, key)
	if err != nil {
		return t, session.Session{}, err
	}
	ss, err := m.d.Sessions.ListSessions(env.Path, key)
	if err != nil {
		return t, session.Session{}, err
	}
	for _, s := range ss {
		if s.ID == id {
			return t, s, nil
		}
	}
	return t, session.Session{}, fmt.Errorf("session %s not found", id)
}

// TypeText types text into a running session followed by Enter, as if the
// user typed it (used by "run next stage").
func (m *Manager) TypeText(id, text string) {
	l, ok := m.get(id)
	if !ok || l.ended.Load() {
		return
	}
	for _, r := range text {
		l.term.SendKey(ports.Key{Code: r, Text: string(r)})
	}
	l.term.SendKey(ports.Key{Code: '\r'})
}
