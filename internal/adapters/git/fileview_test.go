package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// viewOf lists the changes and returns the whole-file view of path.
func viewOf(t *testing.T, wt, path string) ports.FileView {
	t.Helper()
	return viewIn(t, wt, path, ports.ViewAuto)
}

// viewIn lists the changes and returns the view of path in mode.
func viewIn(t *testing.T, wt, path string, mode ports.ViewMode) ports.FileView {
	t.Helper()
	ctx := context.Background()
	g := New()
	files, _, err := g.ChangedFiles(ctx, wt, "main")
	if err != nil {
		t.Fatal(err)
	}
	f, ok := byPath(files)[path]
	if !ok {
		t.Fatalf("%s is not in the changed files: %+v", path, files)
	}
	v, err := g.FileView(ctx, wt, "main", f, mode)
	if err != nil {
		t.Fatalf("FileView(%s): %v", path, err)
	}
	return v
}

func marks(v ports.FileView) string {
	var b strings.Builder
	for _, l := range v.Lines {
		b.WriteString(l.Mark)
	}
	return b.String()
}

func TestFileViewModifiedKeepsRemovedLinesInPlace(t *testing.T) {
	repo, wt := newRepo(t)
	writeIn(t, repo, "keep.txt", "one\ntwo\nthree\nfour\n")
	commitAll(t, repo, "keep")
	gitIn(t, wt, "merge", "-q", "main")
	writeIn(t, wt, "keep.txt", "one\n2\nthree\nfour\nfive\n")

	v := viewOf(t, wt, "keep.txt")
	if got := marks(v); got != " -+  +" {
		t.Fatalf("marks %q, lines %+v", got, v.Lines)
	}
	want := []ports.FileLine{
		{Mark: " ", Old: 1, New: 1, Text: "one"},
		{Mark: "-", Old: 2, Text: "two"},
		{Mark: "+", New: 2, Text: "2"},
		{Mark: " ", Old: 3, New: 3, Text: "three"},
		{Mark: " ", Old: 4, New: 4, Text: "four"},
		{Mark: "+", New: 5, Text: "five"},
	}
	for i, w := range want {
		if v.Lines[i] != w {
			t.Errorf("line %d: %+v, want %+v", i, v.Lines[i], w)
		}
	}
}

func TestFileViewAddedDeletedRenamed(t *testing.T) {
	repo, wt := newRepo(t)
	writeIn(t, repo, "gone.txt", "a\nb\n")
	writeIn(t, repo, "was.go", strings.Repeat("keep line\n", 30))
	commitAll(t, repo, "base")
	gitIn(t, wt, "merge", "-q", "main")

	writeIn(t, wt, "fresh.txt", "x\ny\n")
	gitIn(t, wt, "add", "fresh.txt")
	if err := os.Remove(filepath.Join(wt, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "mv", "was.go", "now.go")
	writeIn(t, wt, "now.go", strings.Repeat("keep line\n", 29)+"changed\n")

	if v := viewOf(t, wt, "fresh.txt"); marks(v) != "++" || v.Lines[1].New != 2 {
		t.Errorf("added: %+v", v)
	}
	if v := viewOf(t, wt, "gone.txt"); marks(v) != "--" || !v.Deleted || v.Lines[1].Old != 2 {
		t.Errorf("deleted: %+v", v)
	}
	v := viewOf(t, wt, "now.go")
	if len(v.Lines) != 31 || v.Lines[29].Mark != "-" || v.Lines[30].Mark != "+" || v.Lines[30].Text != "changed" {
		t.Errorf("renamed with an edit: %d lines, tail %+v", len(v.Lines), v.Lines[len(v.Lines)-3:])
	}
}

func TestFileViewUntrackedIsAllAdded(t *testing.T) {
	_, wt := newRepo(t)
	writeIn(t, wt, "u.txt", "one\ntwo\nthree")
	v := viewOf(t, wt, "u.txt")
	if marks(v) != "+++" || v.Lines[2].Text != "three" || v.Lines[2].New != 3 {
		t.Errorf("untracked: %+v", v)
	}
}

func TestFileViewCRLF(t *testing.T) {
	repo, wt := newRepo(t)
	writeIn(t, repo, "w.txt", "a\r\nb\r\n")
	commitAll(t, repo, "crlf")
	gitIn(t, wt, "merge", "-q", "main")
	writeIn(t, wt, "w.txt", "a\r\nB\r\n")
	writeIn(t, wt, "u.txt", "x\r\ny\r\n")
	for _, p := range []string{"w.txt", "u.txt"} {
		v := viewOf(t, wt, p)
		if len(v.Lines) == 0 {
			t.Fatalf("%s: no lines", p)
		}
		for _, l := range v.Lines {
			if strings.Contains(l.Text, "\r") {
				t.Errorf("%s: carriage return left in %+v", p, l)
			}
		}
	}
	if v := viewOf(t, wt, "w.txt"); marks(v) != " -+" {
		t.Errorf("w.txt marks %q", marks(v))
	}
}

func TestFileViewBinary(t *testing.T) {
	repo, wt := newRepo(t)
	writeIn(t, repo, "img.bin", "a\x00b")
	commitAll(t, repo, "bin")
	gitIn(t, wt, "merge", "-q", "main")
	writeIn(t, wt, "img.bin", "a\x00b\x00c")
	writeIn(t, wt, "new.bin", "\x00\x00\x00\x00")
	for _, p := range []string{"img.bin", "new.bin"} {
		v := viewOf(t, wt, p)
		if !v.Binary || len(v.Lines) != 0 {
			t.Errorf("%s: %+v", p, v)
		}
	}
	if v := viewOf(t, wt, "img.bin"); v.Size != 5 {
		t.Errorf("size %d", v.Size)
	}
}

// lowerLimits shrinks the view limits for one test.
func lowerLimits(t *testing.T, viewLines, wholeLines int, viewBytes, wholeBytes int64) {
	t.Helper()
	vl, wl, vb, wb := maxViewLines, maxWholeLines, maxViewBytes, maxWholeBytes
	maxViewLines, maxWholeLines, maxViewBytes, maxWholeBytes = viewLines, wholeLines, viewBytes, wholeBytes
	t.Cleanup(func() { maxViewLines, maxWholeLines, maxViewBytes, maxWholeBytes = vl, wl, vb, wb })
}

func TestFileViewLimits(t *testing.T) {
	lowerLimits(t, 20, 100, 1000, 2000)
	repo, wt := newRepo(t)
	writeIn(t, repo, "tracked.txt", "start\n")
	commitAll(t, repo, "t")
	gitIn(t, wt, "merge", "-q", "main")

	// Exactly at the limit is shown; one line more is not.
	writeIn(t, wt, "limit.txt", strings.Repeat("x\n", maxViewLines))
	if v := viewOf(t, wt, "limit.txt"); v.TooLarge || len(v.Lines) != maxViewLines {
		t.Errorf("at the limit: tooLarge=%v lines=%d", v.TooLarge, len(v.Lines))
	}
	writeIn(t, wt, "over.txt", strings.Repeat("x\n", maxViewLines+1))
	if v := viewOf(t, wt, "over.txt"); !v.TooLarge || len(v.Lines) != 0 || v.TotalLines != maxViewLines+1 || v.LimitLines != maxViewLines || !v.CanLoadWhole || v.CanLoadChanges {
		t.Errorf("over by lines (untracked): %+v", v)
	}
	writeIn(t, wt, "tracked.txt", strings.Repeat("y\n", maxViewLines+1)) // one removed line plus 21 added
	if v := viewOf(t, wt, "tracked.txt"); !v.TooLarge || len(v.Lines) != 0 || v.TotalLines != maxViewLines+1 || v.LimitLines != maxViewLines || !v.CanLoadWhole || !v.CanLoadChanges {
		t.Errorf("over by lines (tracked): %+v", v)
	}
	writeIn(t, wt, "big.txt", strings.Repeat("0123456789abcdef\n", int(maxViewBytes)/16)) // just over the byte limit
	if v := viewOf(t, wt, "big.txt"); !v.TooLarge || v.Size <= maxViewBytes || v.TotalLines == 0 || v.LimitBytes != maxViewBytes || !v.CanLoadWhole {
		t.Errorf("over by bytes: %+v", v)
	}
	writeIn(t, wt, "huge.txt", strings.Repeat("0123456789abcdef\n", int(maxWholeBytes)/16)) // over the on-demand limit too
	if v := viewOf(t, wt, "huge.txt"); !v.TooLarge || v.CanLoadWhole {
		t.Errorf("over the whole limit: %+v", v)
	}
}

// A file over the view limits loads whole on demand, up to the higher limits.
func TestFileViewWholeOnDemand(t *testing.T) {
	lowerLimits(t, 20, 40, 1000, 2000)
	repo, wt := newRepo(t)
	writeIn(t, repo, "tracked.txt", strings.Repeat("a\n", 30))
	writeIn(t, repo, "gone.txt", strings.Repeat("g\n", 30))
	commitAll(t, repo, "t")
	gitIn(t, wt, "merge", "-q", "main")
	writeIn(t, wt, "tracked.txt", strings.Repeat("a\n", 29)+"b\n")
	gitIn(t, wt, "rm", "-q", "gone.txt")
	writeIn(t, wt, "new.txt", strings.Repeat("n\n", 30))

	for _, path := range []string{"tracked.txt", "gone.txt", "new.txt"} {
		if v := viewOf(t, wt, path); !v.TooLarge {
			t.Errorf("%s: auto view not too large: %d lines", path, len(v.Lines))
		}
	}
	v := viewIn(t, wt, "tracked.txt", ports.ViewWhole)
	if v.TooLarge || v.Mode != ports.ViewWhole || fileLines(v.Lines, false) != 30 || marks(v)[29:] != "-+" {
		t.Errorf("tracked whole: tooLarge=%v mode=%q lines=%d", v.TooLarge, v.Mode, len(v.Lines))
	}
	if v := viewIn(t, wt, "gone.txt", ports.ViewWhole); v.TooLarge || !v.Deleted || len(v.Lines) != 30 {
		t.Errorf("deleted whole: %+v", v)
	}
	if v := viewIn(t, wt, "new.txt", ports.ViewWhole); v.TooLarge || len(v.Lines) != 30 {
		t.Errorf("untracked whole: %+v", v)
	}
	writeIn(t, wt, "new.txt", strings.Repeat("n\n", maxWholeLines+1))
	if v := viewIn(t, wt, "new.txt", ports.ViewWhole); !v.TooLarge || v.LimitLines != maxWholeLines || v.CanLoadWhole || v.CanLoadChanges {
		t.Errorf("over the whole line limit: %+v", v)
	}
}

// A changes-only view holds the changed lines with three lines of context,
// with a gap line wherever unchanged lines were left out.
func TestFileViewChangesOnly(t *testing.T) {
	lowerLimits(t, 20, 40, 1000, 2000)
	repo, wt := newRepo(t)
	var base []string
	for i := 1; i <= 100; i++ {
		base = append(base, fmt.Sprintf("l%d", i))
	}
	writeIn(t, repo, "long.txt", strings.Join(base, "\n")+"\n")
	commitAll(t, repo, "t")
	gitIn(t, wt, "merge", "-q", "main")
	changed := append([]string{}, base...)
	changed[9] = "ten"     // line 10
	changed[79] = "eighty" // line 80
	writeIn(t, wt, "long.txt", strings.Join(changed, "\n")+"\n")

	v := viewIn(t, wt, "long.txt", ports.ViewChanges)
	if v.TooLarge || v.Mode != ports.ViewChanges {
		t.Fatalf("%+v", v)
	}
	// gap, 3 context, -, +, 3 context, gap, 3 context, -, +, 3 context
	if got := marks(v); got != "~   -+   ~   -+   " {
		t.Fatalf("marks %q", got)
	}
	if g := v.Lines[0]; g.Old != 7 || g.New != 7 {
		t.Errorf("first gap %+v", g)
	}
	if g := v.Lines[9]; g.Old != 77 || g.New != 77 {
		t.Errorf("second gap %+v", g)
	}
	if l := v.Lines[5]; l.Mark != ports.MarkAdded || l.New != 10 || l.Text != "ten" {
		t.Errorf("added line %+v", l)
	}

	// An untracked file has no base: its changes are the whole file. A large
	// one asked for its changes is too large again, with nothing more offered.
	writeIn(t, wt, "wide.txt", strings.Repeat("w\n", maxWholeLines+1))
	if v := viewIn(t, wt, "wide.txt", ports.ViewChanges); !v.TooLarge || v.CanLoadWhole || v.CanLoadChanges {
		t.Errorf("large untracked changes: %+v", v)
	}
	writeIn(t, wt, "fresh.txt", "a\nb\n")
	if v := viewIn(t, wt, "fresh.txt", ports.ViewChanges); v.Mode != ports.ViewWhole || marks(v) != "++" {
		t.Errorf("untracked changes: %+v", v)
	}

	// Over the changes-only output limit: a note, no content.
	old := maxChangesOutBytes
	maxChangesOutBytes = 10
	t.Cleanup(func() { maxChangesOutBytes = old })
	if v := viewIn(t, wt, "long.txt", ports.ViewChanges); v.Note == "" || len(v.Lines) != 0 {
		t.Errorf("over the diff limit: %+v", v)
	}
}

func TestFileViewNotes(t *testing.T) {
	ctx := context.Background()
	repo, wt := newRepo(t)
	writeIn(t, repo, "run.sh", "echo hi\n")
	writeIn(t, repo, "empty-me.txt", "")
	commitAll(t, repo, "base")
	gitIn(t, wt, "merge", "-q", "main")

	if err := os.Chmod(filepath.Join(wt, "run.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	if v := viewOf(t, wt, "run.sh"); v.Note != "mode change only" || len(v.Lines) != 0 {
		t.Errorf("mode only: %+v", v)
	}
	writeIn(t, wt, "new-empty.txt", "")
	if v := viewOf(t, wt, "new-empty.txt"); v.Note != "empty file" {
		t.Errorf("empty untracked: %+v", v)
	}

	// Symlinks (tracked and untracked) and a submodule pointer.
	writeIn(t, wt, "target.txt", "t\n")
	if err := os.Symlink("target.txt", filepath.Join(wt, "link")); err != nil {
		t.Fatal(err)
	}
	head, _ := New().run(ctx, wt, "rev-parse", "HEAD")
	gitIn(t, wt, "add", "target.txt", "link")
	gitIn(t, wt, "update-index", "--add", "--cacheinfo", "160000,"+head+",sub")
	gitIn(t, wt, "commit", "-q", "-m", "kinds")
	if err := os.MkdirAll(filepath.Join(wt, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("target.txt", filepath.Join(wt, "ulink")); err != nil {
		t.Fatal(err)
	}
	if v := viewOf(t, wt, "link"); v.Note != "symlink → target.txt" {
		t.Errorf("tracked symlink: %+v", v)
	}
	if v := viewOf(t, wt, "ulink"); v.Note != "symlink → target.txt" {
		t.Errorf("untracked symlink: %+v", v)
	}
	if v := viewOf(t, wt, "sub"); !strings.HasPrefix(v.Note, "submodule: none → "+head[:12]) {
		t.Errorf("submodule: %+v", v)
	}
}

func TestFileViewDoesNotReadOutsideTheWorktree(t *testing.T) {
	_, wt := newRepo(t)
	outside := t.TempDir()
	writeIn(t, outside, "secret", "top secret\n")
	if err := os.Symlink(outside, filepath.Join(wt, "escape")); err != nil {
		t.Fatal(err)
	}
	g := New()
	for _, path := range []string{"escape/secret", "../secret"} {
		for _, status := range []string{"?", "M"} {
			v, err := g.FileView(context.Background(), wt, "main", ports.ChangedFile{Path: path, Status: status, Kind: ports.KindFile}, ports.ViewAuto)
			if err != nil {
				t.Fatalf("%s %s: %v", status, path, err)
			}
			if len(v.Lines) != 0 || !strings.Contains(v.Note, "outside the worktree") {
				t.Errorf("%s %s: read outside the worktree: %+v", status, path, v)
			}
		}
	}
}

func TestParseWholeFileNoNewlineMarker(t *testing.T) {
	out := []byte("diff --git a/f b/f\n--- a/f\n+++ b/f\n@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n\\ No newline at end of file\n")
	lines := parseDiff(out, false)
	if len(lines) != 3 || lines[2].Text != "c" || fmt.Sprint(lines[2].New) != "2" {
		t.Errorf("%+v", lines)
	}
}

// A file name that looks like a pathspec is read literally: its view holds its
// own lines and nothing from other files.
func TestFileViewReadsPathspecLikeNamesLiterally(t *testing.T) {
	repo, wt := newRepo(t)
	writeIn(t, repo, "keep.txt", "base\n")
	commitAll(t, repo, "keep")
	gitIn(t, wt, "merge", "-q", "main")
	writeIn(t, wt, "keep.txt", "base\nchanged keep\n")
	for _, name := range []string{":!zzz", ":(glob)*.txt", ":(top)keep.txt"} {
		writeIn(t, wt, name, "own line\n")
	}
	gitIn(t, wt, "add", "-A")
	for _, name := range []string{":!zzz", ":(glob)*.txt", ":(top)keep.txt"} {
		v := viewOf(t, wt, name)
		if len(v.Lines) != 1 || v.Lines[0].Text != "own line" || v.Lines[0].Mark != ports.MarkAdded {
			t.Errorf("%s: view has %+v", name, v.Lines)
		}
	}
}

// A symlink target with control characters never reaches a note.
func TestFileViewNotesHaveNoControlCharacters(t *testing.T) {
	_, wt := newRepo(t)
	evil := "x\x1b]52;c;aGk=\x07y"
	if err := os.Symlink(evil, filepath.Join(wt, "untracked-link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(evil, filepath.Join(wt, "tracked-link")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "tracked-link")
	for _, p := range []string{"untracked-link", "tracked-link"} {
		v := viewOf(t, wt, p)
		if !strings.HasPrefix(v.Note, "symlink → x") || strings.ContainsAny(v.Note, "\x1b\x07") {
			t.Errorf("%s: note %q", p, v.Note)
		}
	}
}
