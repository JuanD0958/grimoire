package workflows_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime/pprof"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/app/apptest"
	"github.com/JuanD0958/grimoire/internal/app/auditor"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// blockedOnInstallLock runs fn in a goroutine, with the install lock held by
// the caller, and waits until that goroutine sits in a call to function name
// (a substring of its stack frame) blocked on a mutex. It fails the test when
// fn finishes first (it never waited for the lock). It returns the channel
// that closes when fn is done.
func blockedOnInstallLock(t *testing.T, name string, fn func()) <-chan struct{} {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-done:
			t.Fatalf("%s finished while the install lock was held", name)
		default:
		}
		var buf bytes.Buffer
		_ = pprof.Lookup("goroutine").WriteTo(&buf, 2)
		for _, g := range strings.Split(buf.String(), "\n\n") {
			if strings.Contains(g, name) && strings.Contains(g, "sync.(*Mutex).Lock") {
				return done
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s never blocked on the install lock", name)
	return done
}

// F3: a built-in update waits for an install in progress.
func TestUpdateBuiltinWaitsForTheInstallLock(t *testing.T) {
	svc, home, _, _ := setup(t)
	svc.WithInstaller(home)
	release := svc.HoldInstalls()
	done := blockedOnInstallLock(t, "(*Service).UpdateBuiltin", func() { _, _ = svc.UpdateBuiltin(context.Background(), "bug-fix") })
	release()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("UpdateBuiltin never finished after the lock was released")
	}
}

type auditEnv struct {
	svc  *workflows.Service
	home *fsstore.Home
	env  environment.Environment
	key  string
}

// auditTask starts an audit of bug-fix and writes a valid audit.yaml, a proposal
// and accept.md, so approving `accept` would install a custom copy.
func auditTask(t *testing.T) auditEnv {
	t.Helper()
	ctx := context.Background()
	base := apptest.TempDir(t)
	home, err := fsstore.NewHome(filepath.Join(base, ".grimoire"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := home.Init(); err != nil {
		t.Fatal(err)
	}
	if err := home.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(base, "repo")
	apptest.GitRepo(t, repo)
	g := git.New()
	envs := environments.New(g, home, filepath.Join(base, "wt"), nil)
	plan, _ := envs.PlanRegister(ctx, repo)
	env, err := envs.Register(ctx, plan, false)
	if err != nil {
		t.Fatal(err)
	}
	ts := tasks.New(tasks.Deps{Git: g, Worktrees: g, Changes: g, Projects: home, Tasks: home, Sessions: home, Runtime: rt{}}, filepath.Join(base, "wt"))
	svc := workflows.New(home, home, home, "juan", nil).WithInstaller(home).WithAuditStore(home)
	tk, err := auditor.New(ts, svc, home).Start(ctx, env, "bug-fix")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, ".grimoire", "tasks", tk.Key)
	inst, _ := home.Installed("bug-fix")
	for _, f := range inst.Snapshot.Files {
		data := string(f.Data)
		if f.Path == "stages/implementation/instructions.md" {
			data += "\nAdd a test that fails before the fix and passes after it.\n"
		}
		write(t, filepath.Join(dir, "proposed", filepath.FromSlash(f.Path)), data)
	}
	var y strings.Builder
	y.WriteString("rubric_version: 1\nmodel: m\nlevels:\n")
	for _, d := range workflow.AuditDimensions {
		y.WriteString("  - { dimension: " + d.ID + ", level: 75, reason: \"r\" }\n")
	}
	write(t, filepath.Join(dir, "audit.yaml"), y.String())
	write(t, filepath.Join(dir, "accept.md"), "# Accept\n\n## Change note\nnone\n")
	if _, err := svc.ScanArtifacts(ctx, env, tk.Key); err != nil {
		t.Fatal(err)
	}
	return auditEnv{svc: svc, home: home, env: env, key: tk.Key}
}

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// F1: approving an audit takes the install lock, so the base check and the
// install can't be separated by another install.
func TestApproveAuditWaitsForTheInstallLock(t *testing.T) {
	ctx := context.Background()
	a := auditTask(t)
	rv, err := a.svc.ReviewAudit(ctx, a.env, a.key)
	if err != nil || rv.Hash == "" {
		t.Fatalf("%+v %v", rv, err)
	}
	release := a.svc.HoldInstalls()
	var approveErr error
	done := blockedOnInstallLock(t, "(*Service).approveAudit", func() {
		_, approveErr = a.svc.ApproveStage(ctx, a.env, a.key, "accept", workflows.ApproveOptions{DraftHash: rv.Hash})
	})
	release()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the approval never finished after the lock was released")
	}
	if approveErr != nil {
		t.Fatal(approveErr)
	}
	if inst, _ := a.home.Installed("bug-fix"); !inst.Custom {
		t.Error("the copy was not installed")
	}
}
