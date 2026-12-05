package fsstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
)

func tempDir(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestSafeJoin(t *testing.T) {
	root := tempDir(t)
	if p, err := SafeJoin(root, "tasks", "ESM-1", "task.yaml"); err != nil || p != filepath.Join(root, "tasks/ESM-1/task.yaml") {
		t.Errorf("ok path: %q %v", p, err)
	}
	for _, bad := range [][]string{{"..", "x"}, {"a/../../x"}, {"/etc/passwd"}} {
		if _, err := SafeJoin(root, bad...); !errors.Is(err, ErrOutsideRoot) {
			t.Errorf("SafeJoin(%v) = %v, want ErrOutsideRoot", bad, err)
		}
	}
	if _, err := SafeJoin("relative", "x"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("relative root accepted")
	}
	// A symlink inside root pointing outside must be rejected.
	outside := tempDir(t)
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeJoin(root, "link", "file"); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("symlink escape accepted: %v", err)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	p := filepath.Join(tempDir(t), "a", "b.txt")
	if err := WriteFileAtomic(p, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("two"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	st, _ := os.Stat(p)
	if string(b) != "two" || st.Mode().Perm() != 0o600 {
		t.Errorf("got %q %v", b, st.Mode())
	}
	entries, _ := os.ReadDir(filepath.Dir(p))
	if len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
}

func TestWriteYAMLPreservesComments(t *testing.T) {
	p := filepath.Join(tempDir(t), "repositories.yaml")
	orig := `# my registry, edited by hand
version: 1
environments:
  - id: api # the backend
    path: /code/api
last_used: api # keep this
`
	if err := os.WriteFile(p, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	var r environment.Registry
	if err := ReadYAML(p, SchemaRepositories, &r); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(environment.Environment{ID: "web", Path: "/code/web", RegisteredAt: time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}
	r.LastUsed = "web"
	if err := WriteYAML(p, SchemaRepositories, r, 0o600); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	got := string(b)
	for _, want := range []string{"# my registry, edited by hand", "# keep this", "id: web", "last_used: web"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestWriteYAMLRejectsInvalid(t *testing.T) {
	p := filepath.Join(tempDir(t), "repositories.yaml")
	bad := environment.Registry{Version: 1, Environments: []environment.Environment{{ID: "Bad ID", Path: "relative"}}}
	if err := WriteYAML(p, SchemaRepositories, bad, 0o600); err == nil {
		t.Fatal("expected schema error")
	}
	if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("invalid file was written")
	}
}

func TestHomeInitAndProject(t *testing.T) {
	root := filepath.Join(tempDir(t), ".grimoire")
	h, err := NewHome(root, config.Defaults("rt", map[string]any{"binary": "rt"}))
	if err != nil {
		t.Fatal(err)
	}
	first, err := h.Init()
	if err != nil || !first {
		t.Fatalf("Init: %v first=%v", err, first)
	}
	st, _ := os.Stat(root)
	if st.Mode().Perm() != 0o700 {
		t.Errorf("home perm %v", st.Mode().Perm())
	}
	s, err := h.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	if s.UI.PrefixKey != "ctrl+]" || s.Sessions.TerminateTimeout.Duration != 5*time.Second || s.Runtime.Runtimes["rt"]["binary"] != "rt" {
		t.Errorf("settings round trip: %+v", s)
	}
	// Second Init must not overwrite a hand-edited file.
	if err := os.WriteFile(h.SettingsPath(), []byte("# mine\nversion: 1\nui: {prefix_key: \"ctrl+\\\\\", fps: 60}\nsessions: {}\nruntime: {default: rt}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if first, err := h.Init(); err != nil || first {
		t.Fatalf("re-Init: %v %v", err, first)
	}
	if s, err := h.LoadSettings(); err != nil || s.UI.FPS != 60 {
		t.Errorf("hand edit lost: %+v %v", s, err)
	}

	repo := tempDir(t)
	if ok, _ := h.ProjectExists(repo); ok {
		t.Fatal("project exists before init")
	}
	if err := h.InitProject(repo, environment.DefaultProject("api", "api", "main")); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"project.yaml", "memory/architecture.md", "memory/conventions.md", "memory/decisions.md", "tasks", "workflows"} {
		if _, err := os.Stat(filepath.Join(repo, ".grimoire", f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	p, err := h.LoadProject(repo)
	if err != nil || p.ID != "api" || p.Worktrees.Base != "origin/main" {
		t.Errorf("project: %+v %v", p, err)
	}
	// Never writes outside .grimoire (agent config files and .gitignore untouched).
	entries, _ := os.ReadDir(repo)
	if len(entries) != 1 || entries[0].Name() != ".grimoire" {
		t.Errorf("wrote outside .grimoire: %v", entries)
	}
}

func TestLock(t *testing.T) {
	p := filepath.Join(tempDir(t), "runtime", "grimoire.lock")
	l1, err := AcquireLock(p)
	if err != nil {
		t.Fatal(err)
	}
	_, err = AcquireLock(p)
	var locked ErrLocked
	if !errors.As(err, &locked) || locked.PID != os.Getpid() {
		t.Fatalf("second lock: %v", err)
	}
	if err := l1.Release(); err != nil {
		t.Fatal(err)
	}
	l3, err := AcquireLock(p)
	if err != nil {
		t.Fatalf("after release: %v", err)
	}
	_ = l3.Release()
}
