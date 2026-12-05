package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func TestHookGatesImplementPlan(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GRIMOIRE_HOME", home)
	h, _ := fsstore.NewHome(home, config.Settings{})
	taskDir := filepath.Join(t.TempDir(), "ESM-1")
	_ = os.MkdirAll(taskDir, 0o755)

	e, err := workflow.Resolve(&workflow.Loaded{Def: workflow.Def{ID: "sd"}, Stages: []workflow.Stage{
		{ID: "planning", Name: "Planning", Skill: "plan", Outputs: []string{"plan.md"}, Approval: workflow.ApprovalAfter},
		{ID: "implementation", Name: "Implementation", Skill: "implement-plan", DependsOn: []workflow.Dependency{{Stage: "planning", Requires: workflow.RequiresApproved}}, Outputs: []string{"implementation.md"}},
	}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := "6f1c4b2a-1234-4abc-8def-0123456789ab"
	gates, _ := json.Marshal(sessions.Gates{TaskDir: taskDir, Gates: workflow.Gates(e)})
	_ = h.Events().WriteFile(id, sessions.GatesFile, gates)
	st := workflow.NewTaskState(e)
	writeTask := func() {
		tk := task.Task{Version: 1, Key: "ESM-1", Title: "t", Status: task.Active, Worktree: task.Worktree{Path: "/w", Branch: "b"}, Workflow: &st}
		if err := fsstore.WriteYAML(filepath.Join(taskDir, "task.yaml"), fsstore.SchemaTask, tk, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeTask()
	hook := func(prompt string) (int, string) {
		payload, _ := json.Marshal(map[string]string{"session_id": id, "prompt": prompt})
		var stderr bytes.Buffer
		code := run([]string{"hook", "prompt"}, bytes.NewReader(payload), &bytes.Buffer{}, &stderr)
		return code, stderr.String()
	}
	if code, msg := hook("/grimoire:implement-plan"); code != 2 || !strings.Contains(msg, "Planning not approved yet") {
		t.Errorf("before approval: %d %q", code, msg)
	}
	if code, _ := hook("/grimoire:plan"); code != 0 {
		t.Error("plan must not be gated")
	}
	if code, _ := hook("just chatting"); code != 0 {
		t.Error("normal prompt gated")
	}
	st.Stages["planning"] = &workflow.StageStatus{State: workflow.Approved, Approval: &workflow.ApprovalRecord{ArtifactSHA256: "x"}}
	writeTask()
	if code, msg := hook("/grimoire:implement-plan"); code != 0 {
		t.Errorf("after approval: %d %q", code, msg)
	}
	// Unreadable task state fails closed for gated skills.
	_ = os.Remove(filepath.Join(taskDir, "task.yaml"))
	if code, _ := hook("/grimoire:implement-plan"); code != 2 {
		t.Error("missing task.yaml should block")
	}
	lines, _ := os.ReadFile(filepath.Join(home, "runtime", "sessions", id, "events.jsonl"))
	if strings.Count(string(lines), "\n") != 5 {
		t.Errorf("events not recorded:\n%s", lines)
	}
}
