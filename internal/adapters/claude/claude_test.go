package claude

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/session"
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

func TestSystemPromptPointsToFiles(t *testing.T) {
	p := SystemPrompt(ports.LaunchRequest{TaskKey: "LOCAL-1", TaskTitle: "x", EnvID: "api", Worktree: "/w", Branch: "task/local-1", TaskDir: "/r/.grimoire/tasks/LOCAL-1"})
	for _, want := range []string{"LOCAL-1", "/w", "/r/.grimoire/tasks/LOCAL-1/", "task.yaml"} {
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
