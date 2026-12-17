//go:build unix

package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// lintWithin fails the test if linting does not finish: a named pipe used to
// block the read forever.
func lintWithin(t *testing.T, dir string) []workflow.Finding {
	t.Helper()
	done := make(chan []workflow.Finding, 1)
	go func() {
		in, err := LintLoad(dir, "")
		if err != nil {
			t.Error(err)
		}
		done <- workflow.Lint(in)
	}()
	select {
	case got := <-done:
		return got
	case <-time.After(10 * time.Second):
		t.Fatal("lint did not return: it is blocked reading a non-regular file")
		return nil
	}
}

func TestLintLoadNamedPipeDoesNotHang(t *testing.T) {
	dir := draft(t, nil)
	p := filepath.Join(dir, "stages/two/instructions.md")
	_ = os.Remove(p)
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Skip(err)
	}
	f := find(lintWithin(t, dir), "schema", "two")
	if f == nil || !strings.Contains(f.Message, "not a regular file") {
		t.Errorf("finding %+v", f)
	}
}

func TestLintLoadNamedPipeAsWorkflowYAML(t *testing.T) {
	dir := draft(t, nil)
	p := filepath.Join(dir, "workflow.yaml")
	_ = os.Remove(p)
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Skip(err)
	}
	got := lintWithin(t, dir)
	if len(got) != 1 || got[0].Rule != "schema" || !strings.Contains(got[0].Message, "not a regular file") {
		t.Errorf("got %+v", got)
	}
}

func TestLintLoadBrokenSymlinks(t *testing.T) {
	for name, c := range map[string]struct {
		target string
		rule   string
		msg    string
	}{
		"inside":  {"missing.md", "schema", "broken symlink"},
		"outside": {"/nonexistent-outside/file.md", "path-escape", "outside the workflow folder"},
		"parent":  {"../../../elsewhere.md", "path-escape", "outside the workflow folder"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := draft(t, nil)
			p := filepath.Join(dir, "stages/two/instructions.md")
			_ = os.Remove(p)
			if err := os.Symlink(c.target, p); err != nil {
				t.Skip(err)
			}
			f := find(lint(t, dir), c.rule, "two")
			if f == nil || !strings.Contains(f.Message, c.msg) {
				t.Errorf("finding %+v", f)
			}
		})
	}
}
