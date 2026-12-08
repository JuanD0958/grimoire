package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
)

func specsFixture(t *testing.T, external string) (*Home, string, string) {
	t.Helper()
	h, err := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	repo, wt := tempDir(t), tempDir(t)
	p := environment.DefaultProject("api", "api", "main")
	p.Specs.ExternalDir = external
	if err := h.InitProject(repo, p); err != nil {
		t.Fatal(err)
	}
	return h, repo, wt
}

func TestSpecsAccessCreatesPrivateFolder(t *testing.T) {
	h, repo, wt := specsFixture(t, "")
	acc, err := h.SpecsAccess(repo, wt)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(repo, ".grimoire", "specs")
	if acc.Dir != want || acc.ExternalDir != "" || acc.Notice != "" {
		t.Errorf("%+v", acc)
	}
	if info, err := os.Stat(want); err != nil || !info.IsDir() {
		t.Errorf("specs folder not created: %v", err)
	}
	// Idempotent, and nothing is written next to .grimoire or in the worktree.
	if _, err := h.SpecsAccess(repo, wt); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(wt); len(entries) != 0 {
		t.Errorf("worktree touched: %v", entries)
	}
}

func TestSpecsAccessExternalFolder(t *testing.T) {
	h, repo, wt := specsFixture(t, "docs/specs")
	// Folder missing in the worktree: ignored with a notice, nothing created.
	acc, err := h.SpecsAccess(repo, wt)
	if err != nil || acc.ExternalDir != "" || !strings.Contains(acc.Notice, "not a folder") {
		t.Fatalf("missing folder: %+v %v", acc, err)
	}
	if _, err := os.Stat(filepath.Join(wt, "docs")); err == nil {
		t.Error("external folder was created")
	}
	// Present: accepted.
	_ = os.MkdirAll(filepath.Join(wt, "docs", "specs"), 0o755)
	acc, _ = h.SpecsAccess(repo, wt)
	if acc.ExternalDir != filepath.Join(wt, "docs", "specs") || acc.Notice != "" {
		t.Errorf("present folder: %+v", acc)
	}
	// A file instead of a folder.
	_ = os.RemoveAll(filepath.Join(wt, "docs", "specs"))
	_ = os.WriteFile(filepath.Join(wt, "docs", "specs"), []byte("x"), 0o644)
	if acc, _ = h.SpecsAccess(repo, wt); acc.ExternalDir != "" || acc.Notice == "" {
		t.Errorf("file accepted: %+v", acc)
	}
}

func TestSpecsAccessRejectsEscapes(t *testing.T) {
	outside := tempDir(t)
	for _, ext := range []string{"../x", "/etc", "~/specs", ".grimoire/specs"} {
		h, repo, wt := specsFixture(t, "")
		// Write the setting by hand: validation must not depend on the writer.
		pth := filepath.Join(repo, ".grimoire", "project.yaml")
		b, _ := os.ReadFile(pth)
		_ = os.WriteFile(pth, append(b, []byte("specs:\n  external_dir: \""+ext+"\"\n")...), 0o644)
		acc, err := h.SpecsAccess(repo, wt)
		if err != nil || acc.ExternalDir != "" || acc.Notice == "" {
			t.Errorf("%q: %+v %v", ext, acc, err)
		}
	}
	// A symlink inside the worktree that points outside is refused.
	h, repo, wt := specsFixture(t, "docs/specs")
	_ = os.MkdirAll(filepath.Join(wt, "docs"), 0o755)
	if err := os.Symlink(outside, filepath.Join(wt, "docs", "specs")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if acc, _ := h.SpecsAccess(repo, wt); acc.ExternalDir != "" || acc.Notice == "" {
		t.Errorf("symlink escape accepted: %+v", acc)
	}
}

func TestSpecsAccessWithoutProjectFile(t *testing.T) {
	h, _ := NewHome(filepath.Join(tempDir(t), ".grimoire"), config.Defaults("rt", nil))
	repo := tempDir(t)
	acc, err := h.SpecsAccess(repo, tempDir(t))
	// A repo without a project.yaml is normal: no external folder, and no
	// notice either (a notice is only for a file that exists but is unusable).
	if err != nil || acc.Dir == "" || acc.ExternalDir != "" || acc.Notice != "" {
		t.Errorf("%+v %v", acc, err)
	}
}

func TestSpecsAccessExplainsUnreadableProject(t *testing.T) {
	for name, body := range map[string]string{
		"malformed":    "version: 1\nspecs: [unclosed\n",
		"empty folder": "version: 1\nid: api\nspecs:\n  external_dir: \"\"\n",
	} {
		h, repo, wt := specsFixture(t, "")
		_ = os.WriteFile(filepath.Join(repo, ".grimoire", "project.yaml"), []byte(body), 0o644)
		acc, err := h.SpecsAccess(repo, wt)
		if err != nil || acc.Dir == "" || acc.ExternalDir != "" || !strings.Contains(acc.Notice, "project.yaml") {
			t.Errorf("%s: %+v %v", name, acc, err)
		}
	}
}
