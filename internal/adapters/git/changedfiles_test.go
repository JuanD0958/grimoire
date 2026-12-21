package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/ports"
)

func writeIn(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func byPath(files []ports.ChangedFile) map[string]ports.ChangedFile {
	m := map[string]ports.ChangedFile{}
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func commitAll(t *testing.T, dir, msg string) {
	t.Helper()
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", msg)
}

func TestChangedFilesCommittedUncommittedUntracked(t *testing.T) {
	ctx := context.Background()
	g := New()
	_, wt := newRepo(t)

	writeIn(t, wt, "a.go", "package a\n")
	writeIn(t, wt, "keep.txt", "one\ntwo\nthree\n")
	commitAll(t, wt, "first")
	writeIn(t, wt, "b.go", "package b\n\nfunc B() {}\n") // committed on the branch
	commitAll(t, wt, "second")
	writeIn(t, wt, "keep.txt", "one\n2\nthree\nfour\n") // uncommitted edit
	writeIn(t, wt, "dir/new.txt", "x\ny\n")             // untracked, in a subdirectory

	files, resolved, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil || resolved != "main" {
		t.Fatalf("ChangedFiles: %v (resolved %q)", err, resolved)
	}
	m := byPath(files)
	if len(files) != 4 {
		t.Fatalf("want 4 files, got %+v", files)
	}
	if f := m["a.go"]; f.Status != "A" || f.Added != 1 || f.Removed != 0 {
		t.Errorf("a.go: %+v", f)
	}
	if f := m["b.go"]; f.Status != "A" || f.Added != 3 {
		t.Errorf("b.go: %+v", f)
	}
	if f := m["keep.txt"]; f.Status != "A" || f.Added != 4 {
		// keep.txt is new on the branch: counted against the merge-base.
		t.Errorf("keep.txt: %+v", f)
	}
	if f := m["dir/new.txt"]; f.Status != "?" || f.Added != 2 || f.Kind != ports.KindFile {
		t.Errorf("dir/new.txt: %+v", f)
	}
	for i := 1; i < len(files); i++ {
		if files[i-1].Path > files[i].Path {
			t.Errorf("not sorted: %v before %v", files[i-1].Path, files[i].Path)
		}
	}
}

func TestChangedFilesCounts(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, wt := newRepo(t)
	// A file that exists on main, so the branch edit has both + and -.
	writeIn(t, repo, "keep.txt", "one\ntwo\nthree\n")
	commitAll(t, repo, "keep on main")
	gitIn(t, wt, "merge", "-q", "main")
	writeIn(t, wt, "keep.txt", "one\n2\nthree\nfour\n")

	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	if f := byPath(files)["keep.txt"]; f.Status != "M" || f.Added != 2 || f.Removed != 1 {
		t.Errorf("keep.txt: %+v", f)
	}
}

func TestChangedFilesRenameDeleteBinary(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, wt := newRepo(t)
	writeIn(t, repo, "old.go", strings.Repeat("line\n", 20))
	writeIn(t, repo, "edit-old.go", strings.Repeat("keep\n", 20))
	writeIn(t, repo, "gone.txt", "bye\n")
	writeIn(t, repo, "img.bin", "a\x00b\x00c")
	commitAll(t, repo, "base files")
	gitIn(t, wt, "merge", "-q", "main")

	gitIn(t, wt, "mv", "old.go", "new.go")                              // pure rename
	gitIn(t, wt, "mv", "edit-old.go", "edit-new.go")                    // rename with an edit
	writeIn(t, wt, "edit-new.go", strings.Repeat("keep\n", 19)+"new\n") // 1 added, 1 removed
	if err := os.Remove(filepath.Join(wt, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	writeIn(t, wt, "img.bin", "a\x00b\x00c\x00d")
	writeIn(t, wt, "new.bin", "\x00\x01\x02") // untracked binary

	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(files)
	if f := m["new.go"]; f.Status != "R" || f.OldPath != "old.go" || f.Added != 0 || f.Removed != 0 {
		t.Errorf("pure rename: %+v", f)
	}
	if f := m["edit-new.go"]; f.Status != "R" || f.OldPath != "edit-old.go" || f.Added != 1 || f.Removed != 1 {
		t.Errorf("rename with edit: %+v", f)
	}
	if _, ok := m["old.go"]; ok {
		t.Error("the old path of a rename is its own row")
	}
	if f := m["gone.txt"]; f.Status != "D" || f.Removed != 1 {
		t.Errorf("deleted: %+v", f)
	}
	if f := m["img.bin"]; !f.Binary || f.Added != 0 || f.Removed != 0 {
		t.Errorf("tracked binary: %+v", f)
	}
	if f := m["new.bin"]; !f.Binary || f.Status != "?" {
		t.Errorf("untracked binary: %+v", f)
	}
}

func TestChangedFilesAwkwardNames(t *testing.T) {
	ctx := context.Background()
	g := New()
	_, wt := newRepo(t)
	names := []string{"with space.txt", "ünï.txt", "new\nline.txt", `quo"te.txt`}
	for _, n := range names {
		writeIn(t, wt, n, "x\n")
	}
	commitAll(t, wt, "awkward")
	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(files)
	for _, n := range names {
		if f, ok := m[n]; !ok || f.Added != 1 {
			t.Errorf("%q missing or wrong: %+v (all: %+v)", n, f, files)
		}
	}
}

func TestChangedFilesKinds(t *testing.T) {
	ctx := context.Background()
	g := New()
	_, wt := newRepo(t)
	writeIn(t, wt, "target.txt", "t\n")
	if err := os.Symlink("target.txt", filepath.Join(wt, "link")); err != nil {
		t.Fatal(err)
	}
	// A gitlink with no .gitmodules entry is enough for a submodule pointer.
	head, err := g.run(ctx, wt, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "target.txt", "link")
	gitIn(t, wt, "update-index", "--add", "--cacheinfo", "160000,"+head+",sub")
	gitIn(t, wt, "commit", "-q", "-m", "kinds")                          // not add -A: it would drop the gitlink
	if err := os.MkdirAll(filepath.Join(wt, "sub"), 0o755); err != nil { // git ignores a gitlink whose directory is missing
		t.Fatal(err)
	}
	writeIn(t, wt, "untracked-target.txt", "u\n")
	if err := os.Symlink("target.txt", filepath.Join(wt, "untracked-link")); err != nil {
		t.Fatal(err)
	}

	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(files)
	if m["link"].Kind != ports.KindSymlink {
		t.Errorf("tracked symlink: %+v", m["link"])
	}
	if f := m["sub"]; f.Kind != ports.KindSubmodule || f.Added != 0 {
		t.Errorf("submodule: %+v", f)
	}
	if m["untracked-link"].Kind != ports.KindSymlink || m["untracked-link"].Status != "?" {
		t.Errorf("untracked symlink: %+v", m["untracked-link"])
	}
}

func TestChangedFilesModeOnlyAndEmpty(t *testing.T) {
	ctx := context.Background()
	g := New()
	repo, wt := newRepo(t)
	writeIn(t, repo, "run.sh", "echo hi\n")
	commitAll(t, repo, "script")
	gitIn(t, wt, "merge", "-q", "main")
	if err := os.Chmod(filepath.Join(wt, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeIn(t, wt, "empty.txt", "")

	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(files)
	if f := m["run.sh"]; !f.ModeOnly || f.Status != "M" || f.Added != 0 {
		t.Errorf("mode only: %+v", f)
	}
	if f := m["empty.txt"]; f.Status != "?" || f.Added != 0 || f.Binary {
		t.Errorf("empty: %+v", f)
	}
}

func TestChangedFilesNoBase(t *testing.T) {
	ctx := context.Background()
	g := New()
	_, wt := newRepo(t)
	writeIn(t, wt, "a.go", "package a\n")
	commitAll(t, wt, "committed")
	writeIn(t, wt, "b.go", "package b\n")

	files, resolved, err := g.ChangedFiles(ctx, wt, "nope")
	if err != nil || resolved != "" {
		t.Fatalf("resolved %q err %v", resolved, err)
	}
	// Against HEAD only: the committed a.go is not a change, b.go is untracked.
	if len(files) != 1 || files[0].Path != "b.go" || files[0].Status != "?" {
		t.Errorf("files: %+v", files)
	}
}

func TestResolveInside(t *testing.T) {
	root, _ := filepath.EvalSymlinks(t.TempDir())
	outside, _ := filepath.EvalSymlinks(t.TempDir())
	writeIn(t, root, "ok/file.txt", "x")
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "leaf")); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveInside(root, "ok/file.txt"); err != nil || got != filepath.Join(root, "ok", "file.txt") {
		t.Errorf("inside: %q %v", got, err)
	}
	// A symlink as the last element is returned as is, not followed.
	if got, err := resolveInside(root, "leaf"); err != nil || got != filepath.Join(root, "leaf") {
		t.Errorf("leaf symlink: %q %v", got, err)
	}
	for _, rel := range []string{"../x", "/etc/passwd", "escape/secret", "", ".."} {
		if _, err := resolveInside(root, rel); err == nil {
			t.Errorf("%q was accepted", rel)
		}
	}
}

// Counting untracked files is bounded per file and per listing; the rest are
// listed with unknown counts.
func TestChangedFilesUntrackedCountingIsBounded(t *testing.T) {
	ctx := context.Background()
	g := New()
	_, wt := newRepo(t)
	writeIn(t, wt, "a-small.txt", "1\n2\n3\n")
	writeIn(t, wt, "b-big.txt", strings.Repeat("line\n", maxCountFileBytes/5+10)) // over the per-file limit
	writeIn(t, wt, "c-small.txt", "x\n")

	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	m := byPath(files)
	if f := m["a-small.txt"]; f.Added != 3 || f.CountsUnknown {
		t.Errorf("a-small: %+v", f)
	}
	if f := m["b-big.txt"]; !f.CountsUnknown || f.Added != 0 || f.Binary {
		t.Errorf("b-big (over the per-file limit): %+v", f)
	}
	if f := m["c-small.txt"]; f.Added != 1 || f.CountsUnknown {
		t.Errorf("c-small: %+v", f)
	}

	// With a budget of 7 bytes only the first small file fits (6 bytes).
	old := untrackedCountBudget
	untrackedCountBudget = 7
	t.Cleanup(func() { untrackedCountBudget = old })
	files, _, err = g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	m = byPath(files)
	if f := m["a-small.txt"]; f.Added != 3 || f.CountsUnknown {
		t.Errorf("budget: a-small %+v", f)
	}
	if f := m["c-small.txt"]; !f.CountsUnknown {
		t.Errorf("budget: c-small should be unknown once the budget is spent: %+v", f)
	}
}

// A file the list could not count shows its real counts and content when opened.
func TestFileViewOfUncountedFileStillWorks(t *testing.T) {
	_, wt := newRepo(t)
	// Over the 64 KB counting limit, but under the 5000-line and 1 MB view limits.
	writeIn(t, wt, "big.txt", strings.Repeat(strings.Repeat("x", 700)+"\n", 100))
	files, _, err := New().ChangedFiles(context.Background(), wt, "main")
	if err != nil || !byPath(files)["big.txt"].CountsUnknown {
		t.Fatalf("setup: %+v %v", files, err)
	}
	v := viewOf(t, wt, "big.txt")
	if len(v.Lines) != 100 || v.TooLarge {
		t.Errorf("%d lines, tooLarge %v", len(v.Lines), v.TooLarge)
	}
}

func TestCountFileLinesIsBounded(t *testing.T) {
	dir := t.TempDir()
	writeIn(t, dir, "f.txt", "a\nb\nc\n")
	p := filepath.Join(dir, "f.txt")
	if got := countFileLines(p); got != 3 {
		t.Errorf("count = %d, want 3", got)
	}
	old := maxCountBytes
	maxCountBytes = 4
	t.Cleanup(func() { maxCountBytes = old })
	if got := countFileLines(p); got != 0 {
		t.Errorf("a file over the limit was counted: %d", got)
	}
}
