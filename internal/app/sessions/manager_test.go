package sessions_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/adapters/pty"
	"github.com/JuanD0958/grimoire/internal/adapters/vt"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// fakeRuntime launches a shell script instead of a coding agent.
type fakeRuntime struct {
	mu       sync.Mutex
	launches []ports.LaunchRequest
	script   string
}

func (f *fakeRuntime) Name() string { return "fake" }
func (f *fakeRuntime) Detect(context.Context) (ports.RuntimeInfo, error) {
	return ports.RuntimeInfo{Name: "fake", Version: "1.0.0", Supported: true}, nil
}

func (f *fakeRuntime) Launch(_ context.Context, req ports.LaunchRequest) (ports.LaunchSpec, error) {
	f.mu.Lock()
	f.launches = append(f.launches, req)
	f.mu.Unlock()
	env := append(os.Environ(), "TERM=xterm-256color")
	env = append(env, req.Env...)
	mode := "new"
	if req.Resume {
		mode = "resume"
	}
	return ports.LaunchSpec{Argv: []string{"/bin/sh", "-c", f.script, "sh", mode}, Env: env, Dir: req.Worktree}, nil
}

func (f *fakeRuntime) ParseHookEvent(hook string, _ []byte) (session.Event, bool) {
	switch hook {
	case "prompt":
		return session.Event{Kind: session.EventPrompt}, true
	case "stop":
		return session.Event{Kind: session.EventStop}, true
	case "notification":
		return session.Event{Kind: session.EventNotification}, true
	}
	return session.Event{}, false
}

// echoScript prints READY:<mode>, starts a background grandchild (to check
// that terminate kills the whole group), then echoes input lines.
const echoScript = `echo "READY:$1"; sleep 300 & echo $! > "$GRIMOIRE_TASK_DIR/child.pid"; while IFS= read -r l; do echo "got:$l"; done`

type fixture struct {
	m    *sessions.Manager
	rt   *fakeRuntime
	home *fsstore.Home
	env  environment.Environment
	evs  *fsstore.EventLog
}

func setup(t *testing.T) fixture {
	t.Helper()
	base, _ := filepath.EvalSymlinks(t.TempDir())
	home, err := fsstore.NewHome(filepath.Join(base, "home"), config.Defaults("fake", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	_ = os.MkdirAll(repo, 0o755)
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@x.invalid", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@x.invalid", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	g := git.New()
	envs := environments.New(g, home, filepath.Join(base, "home", "worktrees"), nil)
	plan, err := envs.PlanRegister(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	env, err := envs.Register(context.Background(), plan, false)
	if err != nil {
		t.Fatal(err)
	}
	rt := &fakeRuntime{script: echoScript}
	evs := home.Events()
	m := sessions.New(sessions.Deps{
		Runtime: rt, Host: pty.Host{}, Terminals: vt.Factory{}, Worktrees: g,
		Projects: home, Tasks: home, Sessions: home, Events: evs,
	}, sessions.Config{
		WorktreeRoot: filepath.Join(base, "home", "worktrees"), HookCommand: []string{"/bin/true"},
		TerminateTimeout: 300 * time.Millisecond, HomeDir: home.Root,
	})
	t.Cleanup(m.Shutdown)
	return fixture{m: m, rt: rt, home: home, env: env, evs: evs}
}

func waitScreen(t *testing.T, m *sessions.Manager, id, want string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		if f, ok := m.Render(id, true); ok {
			last = f.Content
			if strings.Contains(last, want) {
				return last
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("screen never contained %q; last:\n%s", want, last)
	return ""
}

func typeLine(m *sessions.Manager, id, s string) {
	for _, r := range s {
		m.SendKey(id, ports.Key{Code: r, Text: string(r)})
	}
	m.SendKey(id, ports.Key{Code: 0x0d}) // KeyEnter
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func childPID(t *testing.T, f fixture, key string) int {
	t.Helper()
	dir, _ := f.home.TaskDir(f.env.Path, key)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(filepath.Join(dir, "child.pid")); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				return pid
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("child.pid not written")
	return 0
}

func TestTwoSessionsSwitchTerminateResume(t *testing.T) {
	ctx := context.Background()
	f := setup(t)

	key := f.m.SuggestScratchKey(ctx, f.env)
	if key != "LOCAL-1" {
		t.Fatalf("key %q", key)
	}
	t1, err := f.m.CreateScratchTask(ctx, f.env, "LOCAL-1", "First task")
	if err != nil {
		t.Fatal(err)
	}
	t2, err := f.m.CreateScratchTask(ctx, f.env, "LOCAL-2", "Second")
	if err != nil {
		t.Fatal(err)
	}
	if t1.Worktree.Branch != "task/local-1-first-task" || t1.Worktree.Path == t2.Worktree.Path {
		t.Fatalf("worktrees: %+v %+v", t1.Worktree, t2.Worktree)
	}

	id1, err := f.m.Open(ctx, f.env, t1)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := f.m.Open(ctx, f.env, t2)
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, f.m, id1, "READY:new")
	waitScreen(t, f.m, id2, "READY:new")

	// One live session per task: opening again attaches.
	if again, _ := f.m.Open(ctx, f.env, t1); again != id1 {
		t.Errorf("second open started a new session")
	}

	// Keys reach the right session; switching doesn't disturb the other.
	f.m.SetVisible(id1)
	typeLine(f.m, id1, "hello")
	typeLine(f.m, id2, "world")
	waitScreen(t, f.m, id1, "got:hello")
	s2 := waitScreen(t, f.m, id2, "got:world")
	if strings.Contains(s2, "hello") {
		t.Error("keys leaked between sessions")
	}

	// Resize applies to every session.
	f.m.Resize(ports.Size{Cols: 100, Rows: 30})

	// Hook events → activity.
	_ = f.evs.Append(id2, "prompt", []byte(`{}`))
	f.m.Poll()
	if a := activityOf(f.m, id2); a != session.Working {
		t.Errorf("activity after prompt = %s", a)
	}
	_ = f.evs.Append(id2, "notification", []byte(`{}`))
	f.m.Poll()
	if a := activityOf(f.m, id2); a != session.NeedsAttention {
		t.Errorf("activity after notification = %s", a)
	}

	// Terminate kills the whole process group (no orphans).
	grandchild := childPID(t, f, "LOCAL-1")
	if err := f.m.Terminate(id1); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if alive(grandchild) {
		t.Errorf("grandchild %d survived terminate", grandchild)
	}
	if f.m.LiveCount() != 1 {
		t.Errorf("live = %d", f.m.LiveCount())
	}
	ss, _ := f.home.ListSessions(f.env.Path, "LOCAL-1")
	if len(ss) != 1 || ss[0].ProcessState != session.Exited {
		t.Errorf("after terminate: %+v", ss)
	}

	// Quit: shutdown suspends the rest.
	grandchild2 := childPID(t, f, "LOCAL-2")
	f.m.Shutdown()
	time.Sleep(100 * time.Millisecond)
	if alive(grandchild2) {
		t.Errorf("grandchild %d survived shutdown", grandchild2)
	}
	ss, _ = f.home.ListSessions(f.env.Path, "LOCAL-2")
	if len(ss) != 1 || ss[0].ProcessState != session.Suspended {
		t.Fatalf("after shutdown: %+v", ss)
	}

	// "Next run": a fresh manager resumes the same session id.
	f2 := f
	f2.m = sessions.New(sessions.Deps{
		Runtime: f.rt, Host: pty.Host{}, Terminals: vt.Factory{}, Worktrees: git.New(),
		Projects: f.home, Tasks: f.home, Sessions: f.home, Events: f.evs,
	}, sessions.Config{WorktreeRoot: filepath.Dir(filepath.Dir(t1.Worktree.Path)), HookCommand: []string{"/bin/true"}, TerminateTimeout: 300 * time.Millisecond, HomeDir: f.home.Root})
	t.Cleanup(f2.m.Shutdown)
	hist, err := f2.m.History(ctx, f.env)
	if err != nil || len(hist) != 2 {
		t.Fatalf("history: %+v %v", hist, err)
	}
	t2b, sess, err := f2.m.Lookup(ctx, f.env, "LOCAL-2", id2)
	if err != nil {
		t.Fatal(err)
	}
	rid, err := f2.m.Resume(ctx, f.env, t2b, sess)
	if err != nil || rid != id2 {
		t.Fatalf("resume: %s %v", rid, err)
	}
	waitScreen(t, f2.m, rid, "READY:resume")
	last := f.rt.launches[len(f.rt.launches)-1]
	if !last.Resume || last.SessionID != id2 {
		t.Errorf("launch request: %+v", last)
	}
}

func activityOf(m *sessions.Manager, id string) session.Activity {
	for _, v := range m.LiveViews() {
		if v.ID == id {
			return v.Activity
		}
	}
	return ""
}

func TestRecoverMarksSuspended(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	tk, err := f.m.CreateScratchTask(ctx, f.env, "LOCAL-7", "x")
	if err != nil {
		t.Fatal(err)
	}
	s := session.Session{Version: 1, ID: sessions.NewUUID(), Task: tk.Key, Runtime: "fake", Cwd: tk.Worktree.Path, StartedAt: time.Now().UTC().Truncate(time.Second), ProcessState: session.Running}
	if err := f.home.SaveSession(f.env.Path, s); err != nil {
		t.Fatal(err)
	}
	n, err := f.m.Recover(ctx, []environment.Environment{f.env})
	if err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	ss, _ := f.home.ListSessions(f.env.Path, tk.Key)
	if ss[0].ProcessState != session.Suspended {
		t.Errorf("state %s", ss[0].ProcessState)
	}
}

func TestCrashedSession(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	f.rt.script = `echo boom; exit 3`
	tk, _ := f.m.CreateScratchTask(ctx, f.env, "LOCAL-9", "")
	id, err := f.m.Open(ctx, f.env, tk)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for f.m.LiveCount() != 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	waitScreen(t, f.m, id, "boom")
	ss, _ := f.home.ListSessions(f.env.Path, tk.Key)
	if ss[0].ProcessState != session.Crashed || *ss[0].ExitCode != 3 {
		t.Errorf("got %+v", ss[0])
	}
}
