package fsstore

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"gopkg.in/yaml.v3"
)

// R1.S1: the creator is not part of the seeded built-in set.
func TestCreatorIsNotABuiltin(t *testing.T) {
	ids, err := builtinIDs()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if workflow.IsProtected(id) {
			t.Errorf("protected %q is in the seeded built-in set", id)
		}
	}
}

// R1.S2: every protected id ships a definition, a stage and each protocol it names.
func TestProtectedEmbedIsComplete(t *testing.T) {
	for _, id := range workflow.ProtectedIDs() {
		var def workflow.Def
		b, err := assets.Protected.ReadFile(path.Join("protected", id, "workflow.yaml"))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if err := ValidateYAML(SchemaWorkflow, b); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if err := yaml.Unmarshal(b, &def); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		if def.ID != id || len(def.Stages) == 0 {
			t.Errorf("%s: id %q, stages %v", id, def.ID, def.Stages)
		}
		for _, st := range def.Stages {
			if _, err := fs.Stat(assets.Protected, path.Join("protected", id, "stages", st, "stage.yaml")); err != nil {
				t.Errorf("%s: stage %s: %v", id, st, err)
			}
		}
		for _, p := range def.Protocols {
			if _, err := fs.Stat(assets.Protected, path.Join("protected", "_protocols", p+".md")); err != nil {
				t.Errorf("%s: protocol %s: %v", id, p, err)
			}
		}
	}
}

// R1.S3: the embedded protected workflows lint with no findings.
func TestProtectedWorkflowsLintClean(t *testing.T) {
	root := t.TempDir()
	err := fs.WalkDir(assets.Protected, "protected", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(root, filepath.FromSlash(p[len("protected"):]))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := assets.Protected.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range workflow.ProtectedIDs() {
		in, err := LintLoad(filepath.Join(root, id), "")
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		for _, f := range workflow.Lint(in) {
			t.Errorf("%s: %s %s [%s] %s", id, f.Severity, f.Rule, f.Stage, f.Message)
		}
	}
}
