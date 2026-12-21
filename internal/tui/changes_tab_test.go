package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func cfile(path, status string, added, removed int) ports.ChangedFile {
	return ports.ChangedFile{Path: path, Status: status, Added: added, Removed: removed, Kind: ports.KindFile}
}

// changesModel is a model showing the Changes tab of task T-1 with files.
func changesModel(files ...ports.ChangedFile) *Model {
	m := New(Options{})
	m.workspaceTab, m.focus = tabChanges, focusWorkspace
	m.ws = newWsState("T-1")
	m.ws.changes = tasks.Changes{
		Task:   task.Task{Key: "T-1", Worktree: task.Worktree{Branch: "task/t-1", Base: "origin/main"}},
		Base:   "origin/main",
		Files:  files,
		Totals: tasks.TotalsOf(files),
		Branch: ports.BranchState{Exists: true, Unmerged: 2},
	}
	m.ws.loaded[tabChanges] = true
	m.syncChanges()
	return m
}

func plain(lines []string) string {
	var out []string
	for _, l := range lines {
		out = append(out, ansi.Strip(l))
	}
	return strings.Join(out, "\n")
}

func manyFiles(n int) []ports.ChangedFile {
	var files []ports.ChangedFile
	for i := 0; i < n; i++ {
		files = append(files, cfile(fmt.Sprintf("file%02d.go", i), "M", 1, 0))
	}
	return files
}

// R2.S1: the first file is selected on entry.
func TestChangesFirstFileSelectedOnEntry(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 1, 0), cfile("b.go", "A", 2, 0))
	if f, ok := m.selectedChange(); !ok || f.Path != "a/x.go" {
		t.Errorf("selected %+v %v", f, ok)
	}
}

// R1.S4, R6.S5: the header shows the file count, the totals and the viewed count.
func TestChangesHeaderTotals(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 12, 3), cfile("b.go", "A", 5, 0))
	m.viewedMarks()["b.go"] = viewedMark{list: fileFP(m.ws.changes.Files[1])}
	out := plain(m.changesLines(100, 30))
	for _, want := range []string{"task/t-1", "2 files +17 −3", "1/2 viewed", "+12 −3"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

// R2.S4: a chain of single-child directories is one row.
func TestChangesCompactChain(t *testing.T) {
	m := changesModel(cfile("internal/app/tasks/a.go", "M", 1, 0), cfile("internal/app/tasks/b.go", "M", 1, 0))
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "▾ internal/app/tasks/") {
		t.Errorf("no compact row:\n%s", out)
	}
	if strings.Contains(out, "▾ app/") {
		t.Errorf("nested rows:\n%s", out)
	}
}

// R7.S1: the tree takes about 35% of the body and the view the rest.
func TestChangesTreeHeight(t *testing.T) {
	if got := treeHeight(40, 30); got != 10 {
		t.Errorf("treeHeight(40, 30) = %d, want 10", got)
	}
	if got := treeHeight(40, 14); got != 4 {
		t.Errorf("treeHeight(40, 14) = %d, want 4", got)
	}
	if got := treeHeight(40, 6); got != 3 {
		t.Errorf("floor: %d", got)
	}
	if got := treeHeight(2, 30); got != 2 {
		t.Errorf("fewer rows than the cap: %d", got)
	}
	m := changesModel(manyFiles(40)...)
	lines := m.changesLines(100, 30)
	if len(lines) != 30 {
		t.Fatalf("%d lines, want exactly 30", len(lines))
	}
	treeRows := 0
	for _, l := range lines {
		if strings.Contains(ansi.Strip(l), "M file") {
			treeRows++
		}
	}
	if treeRows != 10 {
		t.Errorf("%d tree rows, want 10", treeRows)
	}
}

// R2.S6: a long list scrolls with the selection and says how many rows are out of view.
func TestChangesTreeScrollsAndCounts(t *testing.T) {
	m := changesModel(manyFiles(40)...)
	m.ws.chg.sel = "file30.go"
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "file30.go") {
		t.Errorf("the selection is out of view:\n%s", out)
	}
	if !strings.Contains(out, "↑") || !strings.Contains(out, "↓") {
		t.Errorf("no above/below counts:\n%s", out)
	}
	if strings.Contains(plain(changesModel(cfile("a.go", "M", 1, 0)).changesLines(100, 30)), "↑") {
		t.Error("counts shown without overflow")
	}
}

// R7.S2: under 14 rows the tree is one strip and the view fills the rest.
func TestChangesStripOnShortPane(t *testing.T) {
	m := changesModel(manyFiles(5)...)
	m.ws.chg.sel = "file02.go"
	lines := m.changesLines(100, 12)
	if len(lines) != 12 {
		t.Fatalf("%d lines", len(lines))
	}
	out := plain(lines)
	if !strings.Contains(out, "file 3/5 file02.go") {
		t.Errorf("no strip:\n%s", out)
	}
	if strings.Contains(out, "▾") {
		t.Errorf("tree shown on a short pane:\n%s", out)
	}
}

// R7.S3: nothing changed.
func TestChangesEmptyStates(t *testing.T) {
	m := changesModel()
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "No changes against origin/main") {
		t.Errorf("empty:\n%s", out)
	}
	m.ws.changes.Base = ""
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "No changes") || !strings.Contains(out, "not found") {
		t.Errorf("empty with no base:\n%s", out)
	}
}

// R1.S3 (display): the base is missing, only uncommitted changes are listed.
func TestChangesBaseNotFoundWarning(t *testing.T) {
	m := changesModel(cfile("a.go", "?", 1, 0))
	m.ws.changes.Base = ""
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "Base origin/main not found; showing uncommitted changes only.") {
		t.Errorf("no warning:\n%s", out)
	}
}

// R7.S4: the worktree is gone.
func TestChangesWorktreeRemoved(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	m.ws.changes.Missing = true
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "The worktree was removed") || strings.Contains(out, "a.go") {
		t.Errorf("removed:\n%s", out)
	}
}

// R7.S5: the hint line fits in 80 columns and names the move, scroll, change and leave keys.
func TestChangesHintFits(t *testing.T) {
	if n := ansi.StringWidth(changesHint); n > 80 {
		t.Errorf("hint is %d columns", n)
	}
	for _, want := range []string{"↑↓ file", "pgup/pgdn scroll", "}{ change", "tab back", "? keys"} {
		if !strings.Contains(changesHint, want) {
			t.Errorf("hint lacks %q", want)
		}
	}
}

// R7.S6: the pull request status is one line.
func TestChangesPullRequestOneLine(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	m.ws.pr = &ports.PullRequest{Number: 42, Title: "Add retry", State: "OPEN", ReviewDecision: "CHANGES_REQUESTED", UnresolvedThreads: 2,
		Checks: []ports.Check{{Name: "lint", State: ports.CheckFail}}}
	lines := m.changesLines(120, 30)
	if len(lines) != 30 {
		t.Fatalf("%d lines", len(lines))
	}
	out := plain(lines[:3])
	if !strings.Contains(out, "PR #42 Add retry") || strings.Contains(out, "failing:") || strings.Contains(out, "/pull/") {
		t.Errorf("pull request line:\n%s", out)
	}
	m.ws.pr, m.ws.prErr = nil, ports.ErrNoCodeHostRemote
	if out := plain(m.changesLines(120, 30)); !strings.Contains(out, "No GitHub remote") {
		t.Errorf("setup hint:\n%s", out)
	}
}

// A renamed file shows where it came from.
func TestChangesRenameRow(t *testing.T) {
	f := cfile("pkg/new.go", "R", 0, 0)
	f.OldPath = "pkg/old.go"
	out := plain(changesModel(f).changesLines(100, 30))
	if !strings.Contains(out, "old.go → new.go") {
		t.Errorf("rename row:\n%s", out)
	}
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		m.onChangesKey(k)
	}
}

func selected(m *Model) string { return m.ws.chg.sel }

// R2.S2: down and up move over the visible rows.
func TestChangesMoveOverRows(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 1, 0), cfile("a/y.go", "M", 1, 0), cfile("b.go", "A", 1, 0))
	// Rows: a/, a/x.go, a/y.go, b.go. The first file is selected on entry.
	if selected(m) != "a/x.go" {
		t.Fatalf("start: %q", selected(m))
	}
	press(m, "down")
	if selected(m) != "a/y.go" {
		t.Errorf("down: %q", selected(m))
	}
	press(m, "j", "j", "j") // stops at the last row
	if selected(m) != "b.go" {
		t.Errorf("past the end: %q", selected(m))
	}
	press(m, "k", "up", "up", "up", "up")
	if selected(m) != "a" {
		t.Errorf("up to the directory: %q", selected(m))
	}
}

// R2.S3: left collapses and right expands a directory; enter toggles it.
func TestChangesCollapseExpand(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 1, 0), cfile("a/y.go", "M", 1, 0), cfile("b.go", "A", 1, 0))
	press(m, "k") // the directory row "a"
	press(m, "left")
	if got := plain(m.changesLines(100, 30)); strings.Contains(got, "x.go") || !strings.Contains(got, "▸ a/") {
		t.Errorf("collapsed:\n%s", got)
	}
	press(m, "right")
	if got := plain(m.changesLines(100, 30)); !strings.Contains(got, "x.go") || !strings.Contains(got, "▾ a/") {
		t.Errorf("expanded:\n%s", got)
	}
	press(m, "enter")
	if len(m.ws.chg.rows) != 2 {
		t.Errorf("enter did not collapse: %d rows", len(m.ws.chg.rows))
	}
	press(m, "h", "l") // left on a collapsed directory and right again
	if len(m.ws.chg.rows) != 4 {
		t.Errorf("%d rows after h, l", len(m.ws.chg.rows))
	}
	// On a file, the fold keys change nothing.
	press(m, "j", "left")
	if selected(m) != "a/x.go" || len(m.ws.chg.rows) != 4 {
		t.Errorf("fold on a file: %q, %d rows", selected(m), len(m.ws.chg.rows))
	}
}

// R2.S5: g and G select the first and last row.
func TestChangesFirstLast(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 1, 0), cfile("b.go", "A", 1, 0), cfile("c.go", "A", 1, 0))
	press(m, "G")
	if selected(m) != "c.go" {
		t.Errorf("G: %q", selected(m))
	}
	press(m, "g")
	if selected(m) != "a" {
		t.Errorf("g: %q", selected(m))
	}
}

// R2.S7: a directory row names the directory and its file count in the separator.
func TestChangesDirectoryRowSeparator(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 3, 1), cfile("a/y.go", "M", 2, 0))
	press(m, "k")
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "─ a · 2 files +5 −1") {
		t.Errorf("separator:\n%s", out)
	}
	if _, ok := m.selectedChange(); ok {
		t.Error("a file is selected on a directory row")
	}
}

// R6.S1: v marks and unmarks.
func TestChangesViewedToggle(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0))
	press(m, "v")
	if !strings.Contains(plain(m.changesLines(100, 30)), "M a.go ✓") || m.viewedCount() != 1 {
		t.Errorf("not marked:\n%s", plain(m.changesLines(100, 30)))
	}
	press(m, "v")
	if m.viewedCount() != 0 {
		t.Error("v again did not unmark")
	}
	press(m, "k", "v") // on a directory: nothing
}

// R6.S2: u goes to the next unviewed file in tree order, wraps, and opens directories.
func TestChangesNextUnviewed(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 1, 0), cfile("b.go", "M", 1, 0), cfile("c.go", "M", 1, 0))
	press(m, "v") // a/x.go viewed
	press(m, "u")
	if selected(m) != "b.go" {
		t.Errorf("first u: %q", selected(m))
	}
	press(m, "v", "u") // b.go viewed, next is c.go
	if selected(m) != "c.go" {
		t.Errorf("second u: %q", selected(m))
	}
	press(m, "G", "g") // collapse nothing; now collapse a/ and go on
	press(m, "left")
	press(m, "j", "j", "j") // a, b.go, c.go ...
	press(m, "v")           // c.go viewed
	press(m, "u")           // only a/x.go is viewed, b.go is viewed, c.go viewed: all viewed
	if m.notice != "all files viewed" {
		t.Errorf("notice %q, selected %q", m.notice, selected(m))
	}
	// Wrap and reveal: unmark a/x.go, collapse its directory, and u from c.go finds it.
	delete(m.viewedMarks(), "a/x.go")
	m.ws.chg.collapsed["a"] = true
	m.syncChanges()
	press(m, "G")
	press(m, "u")
	if selected(m) != "a/x.go" || m.ws.chg.collapsed["a"] {
		t.Errorf("wrap and reveal: selected %q, collapsed %v", selected(m), m.ws.chg.collapsed)
	}
}

// R6.S3: with every file viewed, u keeps the selection and says so.
func TestChangesAllViewed(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0))
	press(m, "v", "j", "v")
	m.notice = ""
	press(m, "u")
	if selected(m) != "b.go" || m.notice != "all files viewed" {
		t.Errorf("selected %q notice %q", selected(m), m.notice)
	}
}

// R6.S6: marks are in memory; a new model starts with none.
func TestChangesViewedNotPersisted(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	press(m, "v")
	if fresh := changesModel(cfile("a.go", "M", 1, 0)); fresh.viewedCount() != 0 {
		t.Error("a new model has marks")
	}
}

// Marks belong to the task: switching tasks and back keeps them.
func TestChangesViewedPerTask(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	press(m, "v")
	m.ws = newWsState("T-2")
	if got := m.viewedMarks(); len(got) != 0 {
		t.Errorf("T-2 has T-1's marks: %v", got)
	}
	m.ws = newWsState("T-1")
	if got := m.viewedMarks(); len(got) != 1 {
		t.Errorf("T-1 lost its marks: %v", got)
	}
}
