package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func TestSettingsJSON(t *testing.T) {
	b, err := SettingsJSON([]string{"/Applications/My App/grimoire", "hook"}, []string{"/Users/u/.grimoire/secrets.yaml"})
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct{ Deny []string }
		Hooks       map[string][]struct {
			Matcher string
			Hooks   []struct{ Command string }
		}
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	if s.Permissions.Deny[0] != "Read(//Users/u/.grimoire/secrets.yaml)" {
		t.Errorf("deny rule must use // absolute form: %v", s.Permissions.Deny)
	}
	if got := s.Hooks["UserPromptSubmit"][0].Hooks[0].Command; got != "'/Applications/My App/grimoire' hook prompt" {
		t.Errorf("hook command not shell-quoted: %q", got)
	}
	if s.Hooks["PreToolUse"][0].Matcher != "*" || len(s.Hooks) != 7 {
		t.Errorf("hooks: %+v", s.Hooks)
	}
}

func TestParseHookEvent(t *testing.T) {
	r := New("")
	ev, ok := r.ParseHookEvent("prompt", []byte(`{"session_id":"abc","prompt":"/grimoire:plan"}`))
	if !ok || ev.Kind != session.EventPrompt || ev.Detail != "/grimoire:plan" || ev.SessionID != "abc" {
		t.Errorf("%+v", ev)
	}
	if ev, _ := r.ParseHookEvent("notification", []byte(`{"message":"Claude needs your permission"}`)); ev.Kind != session.EventNotification {
		t.Errorf("%+v", ev)
	}
	if _, ok := r.ParseHookEvent("bogus", nil); ok {
		t.Error("unknown hook accepted")
	}
}

// Q-22: the range goes inside the quotes, which a path with whitespace needs.
func TestFileReference(t *testing.T) {
	r := New("claude")
	for _, c := range []struct {
		path     string
		from, to int
		want     string
	}{
		{"internal/app/x.go", 0, 0, "@internal/app/x.go"},
		{"internal/app/", 0, 0, "@internal/app/"},
		{"x.go", 4, 4, "@x.go#L4"},
		{"x.go", 3, 5, "@x.go#L3-5"},
		{"my dir/notes file.txt", 0, 0, `@"my dir/notes file.txt"`},
		{"my dir/notes file.txt", 2, 3, `@"my dir/notes file.txt#L2-3"`},
	} {
		if got, ok := r.FileReference(c.path, c.from, c.to); !ok || got != c.want {
			t.Errorf("FileReference(%q, %d, %d) = %q, %v; want %q", c.path, c.from, c.to, got, ok, c.want)
		}
	}
}

// Paths the CLI can't parse, or that could act as input when pasted, are refused.
func TestFileReferenceRefusesUnsafePaths(t *testing.T) {
	r := New("claude")
	for _, p := range []string{"", "c#notes.md", `a "b".txt`, "x\x1b[201~\rrm -rf.go", "a\nb.go", "a\rb.go", "a\tb.go", "a\x7fb.go"} {
		if ref, ok := r.FileReference(p, 0, 0); ok {
			t.Errorf("FileReference(%q) = %q, want refused", p, ref)
		}
	}
}

func TestSystemPromptPointsToFiles(t *testing.T) {
	p := SystemPrompt(ports.LaunchRequest{TaskKey: "LOCAL-1", TaskTitle: "x", EnvID: "api", Worktree: "/w", Branch: "task/local-1", TaskDir: "/r/.grimoire/tasks/LOCAL-1",
		MemoryFiles: []string{"/r/.grimoire/memory/conventions.md"}})
	for _, want := range []string{"LOCAL-1", "/w", "/r/.grimoire/tasks/LOCAL-1/", "task.yaml", "Repo memory (read when relevant): /r/.grimoire/memory/conventions.md"} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in %s", want, p)
		}
	}
}

func TestCompareVersions(t *testing.T) {
	if CompareVersions("2.1.326", MinVersion) != 0 || CompareVersions("2.2.0", "2.1.326") != 1 || CompareVersions("2.1.9", "2.1.326") != -1 {
		t.Error("CompareVersions")
	}
}

func TestLaunchDropsParentSessionEnv(t *testing.T) {
	t.Setenv("CLAUDE_CODE_CHILD_SESSION", "1")
	t.Setenv("CLAUDE_CODE_MESSAGING_TOKEN", "parent-secret")
	t.Setenv("CLAUDE_CONFIG_DIR", "/keep/me")
	dir := t.TempDir()
	r := New("/bin/sh") // any existing binary
	spec, err := r.Launch(t.Context(), ports.LaunchRequest{
		SessionID: "6f1c4b2a-1234-4abc-8def-0123456789ab", RuntimeDir: dir, Worktree: dir,
		HookCommand: []string{"/g", "hook"}, Env: []string{"GRIMOIRE_SESSION_ID=x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	env := strings.Join(spec.Env, "\n")
	for _, bad := range []string{"CLAUDE_CODE_CHILD_SESSION", "parent-secret"} {
		if strings.Contains(env, bad) {
			t.Errorf("leaked %s", bad)
		}
	}
	for _, want := range []string{"CLAUDE_CONFIG_DIR=/keep/me", "GRIMOIRE_SESSION_ID=x", "TERM=xterm-256color"} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %s", want)
		}
	}
	if spec.Argv[1] != "--session-id" || spec.Dir != dir {
		t.Errorf("argv %v", spec.Argv)
	}
}

func testWorkflow(t *testing.T) workflow.Effective {
	e, err := workflow.Resolve(&workflow.Loaded{Def: workflow.Def{ID: "sd"}, Stages: []workflow.Stage{
		{ID: "research", Name: "Research", Skill: "research", Outputs: []string{"research.md"}, Instructions: "Investigate.", Template: "# Research: {{KEY}}"},
		{ID: "planning", Name: "Planning", Skill: "plan", DependsOn: []workflow.Dependency{{Stage: "research"}}, Inputs: []string{"research.md"}, Outputs: []string{"plan.md"}, Approval: workflow.ApprovalAfter, Instructions: "Plan it."},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestGeneratePluginDeterministicAndPrunes(t *testing.T) {
	e := testWorkflow(t)
	dir := filepath.Join(t.TempDir(), "env", "grimoire")
	if err := GeneratePlugin(dir, e, "v1"); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "skills", "plan", "SKILL.md"))
	_ = GeneratePlugin(dir, e, "v1")
	b, _ := os.ReadFile(filepath.Join(dir, "skills", "plan", "SKILL.md"))
	if string(a) != string(b) {
		t.Error("not deterministic")
	}
	for _, want := range []string{"name: plan\n", "## Inputs", "- research.md (if present)", "Plan it.", "`plan.md`", "approval in Grimoire", "Do not edit task.yaml"} {
		if !strings.Contains(string(a), want) {
			t.Errorf("SKILL.md missing %q:\n%s", want, a)
		}
	}
	m, _ := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json"))
	if !strings.Contains(string(m), `"name": "grimoire"`) || !strings.Contains(string(m), "v1+") {
		t.Errorf("manifest %s", m)
	}
	// Removing a stage removes its skill.
	e.Stages = e.Stages[:1]
	e.Stages[0].DependsOn = nil
	if err := GeneratePlugin(dir, e, "v1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "skills", "plan")); !os.IsNotExist(err) {
		t.Error("stale skill kept")
	}
}

func TestLaunchAddsPluginDir(t *testing.T) {
	dir := t.TempDir()
	e := testWorkflow(t)
	r := &Runtime{Binary: "/bin/sh", PluginRoot: filepath.Join(dir, "plugins"), GrimoireVersion: "v1"}
	spec, err := r.Launch(t.Context(), ports.LaunchRequest{SessionID: "6f1c4b2a-1234-4abc-8def-0123456789ab", EnvID: "api", RuntimeDir: dir, Worktree: dir, HookCommand: []string{"/g", "hook"}, Workflow: &e})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(spec.Argv, " ")
	if !strings.Contains(argv, "--plugin-dir "+filepath.Join(dir, "plugins", "api", e.ID, "grimoire")) {
		t.Errorf("argv %s", argv)
	}
	sp, _ := os.ReadFile(filepath.Join(dir, "system-prompt.md"))
	if !strings.Contains(string(sp), "/grimoire:research → /grimoire:plan") {
		t.Errorf("system prompt:\n%s", sp)
	}
}

func TestLaunchAddsSpecsDirAndPromptLines(t *testing.T) {
	dir := t.TempDir()
	r := &Runtime{Binary: "/bin/sh"}
	req := ports.LaunchRequest{SessionID: "6f1c4b2a-1234-4abc-8def-0123456789ab", EnvID: "api", RuntimeDir: dir, Worktree: dir, TaskDir: "/r/.grimoire/tasks/K-1",
		HookCommand: []string{"/g", "hook"}, Specs: ports.SpecsAccess{Dir: "/r/.grimoire/specs", ExternalDir: "/w/docs/specs"}}
	for _, resume := range []bool{false, true} {
		req.Resume = resume
		spec, err := r.Launch(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		argv := strings.Join(spec.Argv, " ")
		if !strings.Contains(argv, "--add-dir /r/.grimoire/tasks/K-1 --add-dir /r/.grimoire/specs") {
			t.Errorf("resume=%v argv %s", resume, argv)
		}
		sp, _ := os.ReadFile(filepath.Join(dir, "system-prompt.md"))
		for _, want := range []string{"Living specs", "/r/.grimoire/specs/index.md", "External spec folder", "/w/docs/specs/"} {
			if !strings.Contains(string(sp), want) {
				t.Errorf("resume=%v prompt missing %q:\n%s", resume, want, sp)
			}
		}
	}
	// Notice instead of an external folder; no specs at all adds nothing.
	p := SystemPrompt(ports.LaunchRequest{Specs: ports.SpecsAccess{Dir: "/s", Notice: "bad"}})
	if !strings.Contains(p, "not available (bad)") {
		t.Errorf("notice missing: %s", p)
	}
	spec, _ := r.Launch(t.Context(), ports.LaunchRequest{SessionID: "6f1c4b2a-1234-4abc-8def-0123456789ab", RuntimeDir: dir, Worktree: dir, TaskDir: "/t", HookCommand: []string{"/g", "hook"}})
	if strings.Count(strings.Join(spec.Argv, " "), "--add-dir") != 1 {
		t.Errorf("argv %v", spec.Argv)
	}
	if strings.Contains(SystemPrompt(ports.LaunchRequest{}), "Living specs") {
		t.Error("prompt mentions specs without access")
	}
}
