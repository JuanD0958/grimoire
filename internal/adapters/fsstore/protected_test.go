package fsstore

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/config"
)

// assertProtectedCopy fails unless dir holds exactly the embedded protected
// files, byte for byte, and nothing else.
func assertProtectedCopy(t *testing.T, dir string) {
	t.Helper()
	want := map[string][]byte{}
	err := fs.WalkDir(assets.Protected, protectedRoot, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := assets.Protected.ReadFile(p)
		want[strings.TrimPrefix(p, protectedRoot+"/")] = b
		return err
	})
	if err != nil || len(want) == 0 {
		t.Fatalf("embed: %v (%d files)", err, len(want))
	}
	got := map[string]bool{}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		got[rel] = true
		b, rerr := os.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		w, ok := want[rel]
		switch {
		case !ok:
			t.Errorf("extra file %s", rel)
		case !bytes.Equal(b, w):
			t.Errorf("%s differs from the embed", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel := range want {
		if !got[rel] {
			t.Errorf("missing %s", rel)
		}
	}
}

func TestProtectedCopyWrittenOnFirstStart(t *testing.T) { // R2.S1
	h := initHome(t)
	assertProtectedCopy(t, h.ProtectedDir())
	if h.protectedErr != nil {
		t.Fatal(h.protectedErr)
	}
}

func TestProtectedCopyEditUndone(t *testing.T) { // R2.S2
	h := initHome(t)
	p := filepath.Join(h.ProtectedDir(), "workflow-creator", "workflow.yaml")
	if err := os.WriteFile(p, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
}

func TestProtectedCopyDeletionUndone(t *testing.T) { // R2.S3
	h := initHome(t)
	if err := os.Remove(filepath.Join(h.ProtectedDir(), "workflow-creator", "workflow.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
	if err := os.RemoveAll(h.ProtectedDir()); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
}

func TestProtectedCopyExtraFilesRemoved(t *testing.T) { // R2.S4
	h := initHome(t)
	if err := os.WriteFile(filepath.Join(h.ProtectedDir(), "workflow-creator", "extra.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(h.ProtectedDir(), "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
	if _, err := os.Stat(filepath.Join(h.ProtectedDir(), "other")); !os.IsNotExist(err) {
		t.Errorf("empty extra folder survived: %v", err)
	}
}

func TestProtectedCopyFollowsTheEmbed(t *testing.T) { // R2.S5
	// A copy written by an older release (different bytes, an old file) is
	// brought to this release's content without any user action.
	h := initHome(t)
	old := filepath.Join(h.ProtectedDir(), "workflow-creator", "stages", "retired")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "stage.yaml"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.ProtectedDir(), "workflow-creator", "workflow.yaml"), []byte("version: 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
}

// tamperProtected edits a file inside the runtime copy.
func tamperProtected(t *testing.T, h *Home) {
	t.Helper()
	p := filepath.Join(h.ProtectedDir(), "workflow-creator", "workflow.yaml")
	if err := os.WriteFile(p, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// SyncProtected only reports and keeps the failure; that start goes on is
// cmd/grimoire's startUnderLock (see its test).
func TestSyncProtectedReportsAndKeepsAWriteFailure(t *testing.T) { // R2.S6
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	h := initHome(t)
	tamperProtected(t, h) // a current copy is never rewritten, so make one differ
	rt := filepath.Join(h.Root, "runtime")
	if err := os.Chmod(rt, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rt, 0o700) })
	if _, err := h.Init(); err != nil {
		t.Fatalf("Init must not fail: %v", err)
	}
	// The caller logs the error and goes on.
	if err := h.SyncProtected(); err == nil || h.protectedErr == nil {
		t.Fatalf("the write error was not reported and kept: %v / %v", err, h.protectedErr)
	}
	// The other workflows are unaffected.
	if ids, err := listDirs(h.WorkflowsDir()); err != nil || len(ids) == 0 {
		t.Errorf("seeded workflows: %v %v", ids, err)
	}
}

func TestProtectedCopySymlinkReplaced(t *testing.T) { // R2.S7
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	h := initHome(t)
	target := t.TempDir()
	keep := filepath.Join(target, "keep.txt")
	if err := os.WriteFile(keep, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(h.ProtectedDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, h.ProtectedDir()); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(h.ProtectedDir()); err != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("not a real folder: %v %v", fi, err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
	if b, err := os.ReadFile(keep); err != nil || string(b) != "mine" {
		t.Errorf("link target was touched: %q %v", b, err)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 1 {
		t.Errorf("link target gained files: %v", entries)
	}
}

func TestProtectedScratchFoldersCleaned(t *testing.T) {
	h := initHome(t)
	stale := filepath.Join(h.Root, "runtime", protectedTmpPrefix+"new-crashed")
	if err := os.MkdirAll(stale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("stale scratch folder kept: %v", err)
	}
}

// fileIDs returns os.FileInfo for ProtectedDir and every entry in it, keyed
// by relative path, so two snapshots can be compared with os.SameFile.
func fileIDs(t *testing.T, dir string) map[string]os.FileInfo {
	t.Helper()
	out := map[string]os.FileInfo{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(p)
		rel, _ := filepath.Rel(dir, p)
		out[rel] = fi
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSyncProtectedIsANoOpWhenCurrent(t *testing.T) { // review 1: no window on a normal start
	h := initHome(t)
	before := fileIDs(t, h.ProtectedDir())
	rtBefore, _ := os.ReadDir(filepath.Join(h.Root, "runtime"))
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	after := fileIDs(t, h.ProtectedDir())
	if len(before) != len(after) {
		t.Fatalf("entries: %d then %d", len(before), len(after))
	}
	for rel, b := range before {
		a, ok := after[rel]
		if !ok || !os.SameFile(a, b) || !a.ModTime().Equal(b.ModTime()) {
			t.Errorf("%q was rewritten by a sync of a current copy", rel)
		}
	}
	if rtAfter, _ := os.ReadDir(filepath.Join(h.Root, "runtime")); len(rtAfter) != len(rtBefore) {
		t.Errorf("runtime/ changed: %d then %d entries", len(rtBefore), len(rtAfter))
	}
}

func TestInitDoesNotTouchTheProtectedCopy(t *testing.T) { // review 1: Init runs before the lock
	// A fresh home that only ran Init has no runtime copy: writing it is
	// SyncProtected's job, done once the lock is held.
	fresh, err := NewHome(filepath.Join(t.TempDir(), "home"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.Init(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(fresh.ProtectedDir()); !os.IsNotExist(err) {
		t.Fatalf("Init wrote the runtime copy: %v", err)
	}

	// A second launch (a second Home over the same root) that Inits, as one the
	// lock is about to refuse would, leaves the running instance's copy alone,
	// even a tampered one: only SyncProtected repairs it.
	h := initHome(t)
	tamperProtected(t, h)
	before := fileIDs(t, h.ProtectedDir())
	second, err := NewHome(h.Root, config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Init(); err != nil {
		t.Fatal(err)
	}
	for rel, b := range before {
		if a := fileIDs(t, h.ProtectedDir())[rel]; a == nil || !os.SameFile(a, b) {
			t.Errorf("%q was replaced by a second Init", rel)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(h.ProtectedDir(), "workflow-creator", "workflow.yaml")); string(b) != "tampered" {
		t.Error("a second Init repaired the copy")
	}
}

func TestSymlinkWithIdenticalBytesIsNotCurrent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	h := initHome(t)
	p := filepath.Join(h.ProtectedDir(), "workflow-creator", "workflow.yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "same.yaml")
	if err := os.WriteFile(other, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, p); err != nil {
		t.Fatal(err)
	}
	if err := h.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(p); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("still a link: %v %v", fi, err)
	}
	assertProtectedCopy(t, h.ProtectedDir())
}
