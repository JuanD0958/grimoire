package fsstore

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// Every built-in workflow must lint with no findings at all, so a future
// built-in cannot ship broken or noisy. Folders are discovered at run time.
func TestBuiltinWorkflowsLintClean(t *testing.T) {
	root := t.TempDir()
	entries, err := fs.ReadDir(assets.Workflows, "workflows")
	if err != nil {
		t.Fatal(err)
	}
	// Lay the embedded tree out like a workflows root (workflows/<id>, _protocols).
	err = fs.WalkDir(assets.Workflows, "workflows", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dst := filepath.Join(root, filepath.FromSlash(p[len("workflows"):]))
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		b, err := assets.Workflows.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	linted := 0
	for _, e := range entries {
		if !e.IsDir() || e.Name() == ProtocolsDir {
			continue
		}
		if _, err := assets.Workflows.ReadFile(path.Join("workflows", e.Name(), "workflow.yaml")); err != nil {
			continue
		}
		linted++
		t.Run(e.Name(), func(t *testing.T) {
			in, err := LintLoad(filepath.Join(root, e.Name()), "")
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range workflow.Lint(in) {
				t.Errorf("%s %s [%s] %s", f.Severity, f.Rule, f.Stage, f.Message)
			}
		})
	}
	if linted == 0 {
		t.Fatal("no built-in workflows found")
	}
}
