package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// resolveCreator loads the protected workflow from a fresh home, the way the
// app does, with the global workflows folder removed to prove it is not read.
func resolveCreator(t *testing.T) workflow.Effective {
	t.Helper()
	return resolveProtected(t, workflow.CreatorID)
}

func resolveProtected(t *testing.T, id string) workflow.Effective {
	t.Helper()
	h, err := fsstore.NewHome(filepath.Join(t.TempDir(), "home"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(h.WorkflowsDir()); err != nil { // R9.S3
		t.Fatal(err)
	}
	l, err := h.LoadGlobalWorkflow(id)
	if err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// R9.S1, R9.S2, R9.S3.
func TestProtectedWorkflowGetsAPluginLikeAnyOther(t *testing.T) {
	e := resolveCreator(t)
	if e.Source != workflow.Protected || len(e.Stages) == 0 {
		t.Fatalf("%+v", e)
	}
	root := t.TempDir()
	dir := PluginDir(root, "env", workflow.CreatorID)
	if want := filepath.Join(root, "env", "workflow-creator", PluginName); dir != want {
		t.Fatalf("plugin dir %s, want %s", dir, want)
	}
	if err := GeneratePlugin(dir, e, "v1"); err != nil {
		t.Fatal(err)
	}
	first := map[string]string{}
	for _, s := range e.Stages {
		p := filepath.Join(dir, "skills", s.Skill, "SKILL.md")
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("skill %s: %v", s.Skill, err)
		}
		first[p] = string(b)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude-plugin", "plugin.json")); err != nil {
		t.Errorf("manifest: %v", err)
	}
	// R9.S2: a second generation, even from a second load, is byte-identical.
	if err := GeneratePlugin(dir, resolveCreator(t), "v1"); err != nil {
		t.Fatal(err)
	}
	for p, want := range first {
		if got, _ := os.ReadFile(p); string(got) != want {
			t.Errorf("%s changed on regeneration", p)
		}
	}
}

// R13.S6: the auditor gets a plugin, with one skill per stage, byte-identical on a second run.
func TestAuditorGetsAPlugin(t *testing.T) {
	e := resolveProtected(t, workflow.AuditorID)
	if e.Source != workflow.Protected || len(e.Stages) != 4 {
		t.Fatalf("%+v", e)
	}
	root := t.TempDir()
	dir := PluginDir(root, "env", workflow.AuditorID)
	if want := filepath.Join(root, "env", "workflow-auditor", PluginName); dir != want {
		t.Fatalf("plugin dir %s, want %s", dir, want)
	}
	read := func() map[string]string {
		if err := GeneratePlugin(dir, e, "v1"); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, s := range e.Stages {
			b, err := os.ReadFile(filepath.Join(dir, "skills", s.Skill, "SKILL.md"))
			if err != nil {
				t.Fatalf("skill %s: %v", s.Skill, err)
			}
			out[s.Skill] = string(b)
		}
		return out
	}
	first, second := read(), read()
	for k, v := range first {
		if second[k] != v {
			t.Errorf("skill %s differs on a second generation", k)
		}
	}
}
