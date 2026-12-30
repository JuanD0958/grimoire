package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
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
	m.ws.chg.loadedOK = true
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
	for _, want := range []string{"task/t-1", "vs origin/main", "2 files +17 −3", "1/2 viewed", "+12 −3"} {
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
	if got := treeHeight(40, 30, 27, 35); got != 10 {
		t.Errorf("treeHeight(40, 30) = %d, want 10", got)
	}
	if got := treeHeight(40, 14, 11, 35); got != 4 {
		t.Errorf("treeHeight(40, 14) = %d, want 4", got)
	}
	if got := treeHeight(40, 6, 3, 35); got != 3 {
		t.Errorf("floor: %d", got)
	}
	if got := treeHeight(2, 30, 27, 35); got != 2 {
		t.Errorf("fewer rows than the cap: %d", got)
	}
	if got := treeHeight(40, 30, 27, 90); got != 22 {
		t.Errorf("the file view keeps %d rows: got %d", viewMinRows, got)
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

// treeRows renders the Changes tab in body rows and counts the tree's file rows.
func treeRows(t *testing.T, m *Model, body int) int {
	t.Helper()
	lines := m.changesLines(100, body)
	if len(lines) != body {
		t.Fatalf("%d lines, want exactly %d", len(lines), body)
	}
	n := 0
	for _, l := range lines {
		if strings.Contains(ansi.Strip(l), "M file") {
			n++
		}
	}
	return n
}

// + (or =) and - resize the tree one step at a time, within the bounds.
func TestChangesTreeResize(t *testing.T) {
	m := changesModel(manyFiles(40)...)
	steps := []struct {
		keys []string
		want int
	}{
		{nil, 10},                // 35% of 30
		{[]string{"+"}, 13},      // 45%
		{[]string{"="}, 16},      // 55%
		{[]string{"-", "-"}, 10}, // back to 35%
		{repeat("+", 10), 20},    // the file view keeps its 5 rows (30 - 2 head - 3 separator - 5)
		{[]string{"-"}, 17},      // one press counts at once from the top
		{repeat("-", 10), 3},     // the tree keeps 3 rows
		{[]string{"+"}, 6},       // and one press counts at once from the bottom
	}
	for _, s := range steps {
		press(m, s.keys...)
		if got := treeRows(t, m, 30); got != s.want {
			t.Errorf("after %v: %d tree rows, want %d", s.keys, got, s.want)
		}
	}
}

func repeat(k string, n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = k
	}
	return out
}

// m swaps the tree for the strip and back, at the tree's last size; the
// selection and page keys keep working while it is hidden.
func TestChangesTreeHide(t *testing.T) {
	m := changesModel(manyFiles(40)...)
	treeRows(t, m, 30) // keys size the tree the last render showed
	press(m, "+")
	if got := treeRows(t, m, 30); got != 13 {
		t.Fatalf("start: %d tree rows", got)
	}
	press(m, "m", "j")
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "file 2/40 file01.go") {
		t.Errorf("no strip after m j:\n%s", out)
	}
	if got := treeRows(t, m, 30); got != 0 {
		t.Errorf("%d tree rows while hidden", got)
	}
	if want := 30 - 2 - 1 - bandRows; m.ws.chg.viewH != want { // header, PR line, strip, separator
		t.Errorf("file view %d rows, want %d", m.ws.chg.viewH, want)
	}
	press(m, "m")
	if got := treeRows(t, m, 30); got != 13 {
		t.Errorf("after m again: %d tree rows, want 13", got)
	}
	press(m, "m", "-") // resizing shows the tree again
	if got := treeRows(t, m, 30); got != 10 {
		t.Errorf("after m -: %d tree rows, want 10", got)
	}
}

// The tree keeps its share when the pane is resized, and its size and hidden
// state when the task changes.
func TestChangesTreeLayoutKept(t *testing.T) {
	m := changesModel(manyFiles(40)...)
	treeRows(t, m, 30)
	press(m, "+") // 45%
	if got := treeRows(t, m, 60); got != 27 {
		t.Errorf("taller pane: %d tree rows, want 27", got)
	}
	if got := treeRows(t, m, 20); got != 9 {
		t.Errorf("shorter pane: %d tree rows, want 9", got)
	}
	press(m, "m")
	m.ws = newWsState("T-2")
	m.ws.changes = tasks.Changes{Base: "origin/main", Files: manyFiles(40), Totals: tasks.TotalsOf(manyFiles(40))}
	m.syncChanges()
	if got := treeRows(t, m, 30); got != 0 {
		t.Errorf("T-2 shows the tree: %d rows", got)
	}
	press(m, "m")
	if got := treeRows(t, m, 30); got != 13 {
		t.Errorf("T-2 tree: %d rows, want 13", got)
	}
}

// + and - do nothing without a tree to size, so the chosen share survives a
// short pane or a task with no changes.
func TestChangesTreeResizeNeedsTree(t *testing.T) {
	m := changesModel(manyFiles(40)...)
	treeRows(t, m, 30)
	press(m, "+", "m") // 45%, hidden
	m.changesLines(100, 12)
	press(m, "+", "+")
	if m.chgLayout.pct != 45 || !m.chgLayout.hidden {
		t.Errorf("short pane changed the layout: %+v", m.chgLayout)
	}
	empty := changesModel()
	press(empty, repeat("+", 8)...) // before any render, then with nothing to show
	empty.changesLines(100, 30)
	press(empty, repeat("+", 8)...)
	if empty.chgLayout.pct != 0 {
		t.Errorf("no files changed the share: %d", empty.chgLayout.pct)
	}
	press(m, "m")
	if got := treeRows(t, m, 30); got != 13 {
		t.Errorf("after the short pane: %d tree rows, want 13", got)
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
	for _, want := range []string{"↑↓ file", "pgup/pgdn scroll", "}{ change", "@ ask", "tab back", "? keys"} {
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

// ------------------------------------------------------------ the file view

// stubTasks answers FileView from a map and records the paths it was asked
// for. A load in a mode other than ViewAuto is recorded and looked up as
// "path#mode", falling back to the path alone.
type stubTasks struct {
	Tasks
	views map[string]ports.FileView
	errs  map[string]error
	calls *[]string
}

func (s stubTasks) FileView(_ context.Context, _ environment.Environment, _ string, f ports.ChangedFile, mode ports.ViewMode) (ports.FileView, error) {
	id := f.Path
	if mode != ports.ViewAuto {
		id += "#" + string(mode)
	}
	*s.calls = append(*s.calls, id)
	if err := s.errs[f.Path]; err != nil {
		return ports.FileView{}, err
	}
	if v, ok := s.views[id]; ok {
		return v, nil
	}
	return s.views[f.Path], nil
}

// numbered builds a view of n lines whose changes (an added line, or a
// removed line followed by an added one) are at the given line indexes.
func numbered(n int, added ...int) ports.FileView {
	set := map[int]bool{}
	for _, a := range added {
		set[a] = true
	}
	var lines []ports.FileLine
	for i := 1; i <= n; i++ {
		mark := ports.MarkSame
		if set[i] {
			mark = ports.MarkAdded
		}
		l := ports.FileLine{Mark: mark, Old: i, New: i, Text: fmt.Sprintf("line %d", i)}
		if mark == ports.MarkAdded {
			l.Old = 0
		}
		lines = append(lines, l)
	}
	return ports.FileView{Lines: lines}
}

// withTasks wires a stub so loads run, and returns the calls it records.
func withTasks(m *Model, views map[string]ports.FileView) *[]string {
	calls := &[]string{}
	m.opts.Tasks = stubTasks{views: views, errs: map[string]error{}, calls: calls}
	m.env, m.hasEnv = environment.Environment{ID: "e"}, true
	m.ctx = context.Background()
	return calls
}

// load runs a command returned by the model and feeds its message back.
func load(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no command to run")
	}
	m.Update(cmd())
}

// R3.S1: the view opens a few lines above the first change.
func TestChangesFileOpensOnFirstChange(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": numbered(900, 840)})
	load(t, m, m.loadSelectedNow())
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "840 + line 840") {
		t.Errorf("first change not visible:\n%s", out)
	}
	if strings.Contains(out, " line 1\n") || strings.Contains(out, "line 836") {
		t.Errorf("not scrolled to the change:\n%s", out)
	}
	if !strings.Contains(out, "change 1/1") {
		t.Errorf("no change counter:\n%s", out)
	}
}

// R3.S2: added and removed lines carry gutter symbols; removed lines stay in place.
func TestChangesFileMarking(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 1))
	withTasks(m, map[string]ports.FileView{"a.go": {Lines: []ports.FileLine{
		{Mark: " ", Old: 1, New: 1, Text: "keep"},
		{Mark: "-", Old: 2, Text: "gone"},
		{Mark: "+", New: 2, Text: "new"},
	}}})
	load(t, m, m.loadSelectedNow())
	out := plain(m.changesLines(100, 30))
	for _, want := range []string{"1   keep", "2 − gone", "2 + new"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if strings.Index(out, "− gone") > strings.Index(out, "+ new") {
		t.Errorf("removed line is not before its replacement:\n%s", out)
	}
}

// R3.S3, R3.S4: } and { move between changes, and stop at the ends.
func TestChangesJumpBetweenChanges(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 7, 0))
	withTasks(m, map[string]ports.FileView{"a.go": numbered(200, 10, 40, 80, 120)})
	load(t, m, m.loadSelectedNow())
	has := func(s string) bool { return strings.Contains(plain(m.changesLines(100, 30)), s) }
	press(m, "}")
	if !has("change 2/4") || !has("40 + line 40") {
		t.Errorf("after }:\n%s", plain(m.changesLines(100, 30)))
	}
	press(m, "}", "}", "}", "}")
	if !has("change 4/4") || !has("120 + line 120") {
		t.Errorf("at the last change:\n%s", plain(m.changesLines(100, 30)))
	}
	press(m, "{", "{", "{", "{", "{")
	if !has("change 1/4") || !has("10 + line 10") {
		t.Errorf("at the first change:\n%s", plain(m.changesLines(100, 30)))
	}
}

// Paging: a page is the view's height minus one; ctrl+d is half of it; the end is clamped.
func TestChangesPaging(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": numbered(100, 1)})
	load(t, m, m.loadSelectedNow())
	m.changesLines(100, 30)
	h := m.ws.chg.viewH
	if h < 10 {
		t.Fatalf("view height %d", h)
	}
	press(m, "pgdown")
	if m.ws.chg.fileTop != h-1 {
		t.Errorf("page: top %d, want %d", m.ws.chg.fileTop, h-1)
	}
	press(m, "pgup", "ctrl+d")
	if m.ws.chg.fileTop != h/2 {
		t.Errorf("half page: top %d, want %d", m.ws.chg.fileTop, h/2)
	}
	press(m, "ctrl+u", "ctrl+u")
	if m.ws.chg.fileTop != 0 {
		t.Errorf("up past the top: %d", m.ws.chg.fileTop)
	}
	for i := 0; i < 20; i++ {
		press(m, "space")
	}
	if want := 100 - h; m.ws.chg.fileTop != want {
		t.Errorf("down past the end: top %d, want %d", m.ws.chg.fileTop, want)
	}
}

// R3.S5, R3.S6: an untracked file is all added; a deleted file shows a badge.
func TestChangesAddedAndDeletedViews(t *testing.T) {
	m := changesModel(cfile("new.go", "?", 2, 0), cfile("old.go", "D", 0, 2))
	withTasks(m, map[string]ports.FileView{
		"new.go": {Lines: []ports.FileLine{{Mark: "+", New: 1, Text: "a"}, {Mark: "+", New: 2, Text: "b"}}},
		"old.go": {Deleted: true, Lines: []ports.FileLine{{Mark: "-", Old: 1, Text: "x"}, {Mark: "-", Old: 2, Text: "y"}}},
	})
	load(t, m, m.loadSelectedNow())
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "1 + a") || !strings.Contains(out, "2 + b") {
		t.Errorf("added:\n%s", out)
	}
	press(m, "j")
	load(t, m, m.loadSelectedNow())
	out := plain(m.changesLines(100, 30))
	if !strings.Contains(out, "1 − x") || !strings.Contains(out, "deleted") {
		t.Errorf("deleted:\n%s", out)
	}
}

// R3.S8: a new selection opens on that file's first change, not the old scroll position.
func TestChangesNewSelectionResetsView(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": numbered(300, 200), "b.go": numbered(300, 50)})
	load(t, m, m.loadSelectedNow())
	press(m, "pgdown")
	cmd := m.moveSelection(1)
	if cmd == nil {
		t.Fatal("selecting another file schedules a load")
	}
	tick, ok := cmd().(changeLoadTickMsg)
	if !ok {
		t.Fatal("not a load tick")
	}
	_, loadCmd := m.Update(tick)
	load(t, m, loadCmd)
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "50 + line 50") {
		t.Errorf("b.go does not open on its first change:\n%s", out)
	}
}

// R9.S1: only the file the selection settles on is loaded.
func TestChangesHoldingAKeyLoadsOneFile(t *testing.T) {
	files := manyFiles(20)
	m := changesModel(files...)
	calls := withTasks(m, map[string]ports.FileView{})
	var ticks []changeLoadTickMsg
	for i := 0; i < 19; i++ {
		cmd := m.moveSelection(1)
		ticks = append(ticks, cmd().(changeLoadTickMsg))
	}
	for _, tk := range ticks {
		if _, cmd := m.Update(tk); cmd != nil {
			load(t, m, cmd)
		}
	}
	if len(*calls) != 1 || (*calls)[0] != "file19.go" {
		t.Errorf("loaded %v, want only file19.go", *calls)
	}
}

// R9.S2: a file that arrives after the selection moved on is dropped.
func TestChangesStaleResultDropped(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": numbered(10, 5), "b.go": numbered(10, 7)})
	loadA := m.loadFileCmd(m.ws.changes.Files[0], m.ws.chg.seq)
	m.moveSelection(1) // b.go selected; the answer for a.go is still in flight
	m.Update(loadA())
	if m.ws.chg.view != nil || m.ws.chg.viewPath == "a.go" {
		t.Errorf("a stale view was shown: %+v", m.ws.chg.view)
	}
}

// R9.S1: the previous view stays until the next one arrives; no loading message.
func TestChangesKeepsPreviousViewWhileLoading(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": numbered(10, 5), "b.go": numbered(10, 7)})
	load(t, m, m.loadSelectedNow())
	m.moveSelection(1)
	out := plain(m.changesLines(100, 30))
	if strings.Contains(out, "Loading") || !strings.Contains(out, "line 5") {
		t.Errorf("view replaced while loading:\n%s", out)
	}
}

// R9.S6: a file that can't be read shows its error; the tree still works.
func TestChangesLoadError(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0))
	calls := withTasks(m, map[string]ports.FileView{"b.go": numbered(10, 5)})
	m.opts.Tasks.(stubTasks).errs["a.go"] = errors.New("permission denied")
	load(t, m, m.loadSelectedNow())
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "permission denied") || !strings.Contains(out, "b.go") {
		t.Errorf("error view:\n%s", out)
	}
	press(m, "j")
	load(t, m, m.loadSelectedNow())
	if out := plain(m.changesLines(100, 30)); strings.Contains(out, "permission denied") || !strings.Contains(out, "line 5") {
		t.Errorf("b.go after the error:\n%s", out)
	}
	if len(*calls) != 2 {
		t.Errorf("calls %v", *calls)
	}
}

// R5.S1-S4, S7 (display): a file without lines shows a one-line description.
func TestChangesSpecialFileDescriptions(t *testing.T) {
	cases := map[string]struct {
		view ports.FileView
		want string
	}{
		"binary":    {ports.FileView{Binary: true, Size: 4096}, "binary file, 4.0 KB"},
		"toolarge":  {ports.FileView{TooLarge: true, Size: 3 << 20, TotalLines: 6000}, "large file (6000 lines, 3.0 MB)"},
		"toolarge2": {ports.FileView{TooLarge: true, Size: 2 << 20}, "large file (2.0 MB)"},
		"symlink":   {ports.FileView{Note: "symlink → target.txt"}, "symlink → target.txt"},
		"empty":     {ports.FileView{Note: "empty file"}, "empty file"},
		"mode":      {ports.FileView{Note: "mode change only"}, "mode change only"},
	}
	for name, c := range cases {
		m := changesModel(cfile("x", "M", 1, 0))
		withTasks(m, map[string]ports.FileView{"x": c.view})
		load(t, m, m.loadSelectedNow())
		if out := plain(m.changesLines(100, 30)); !strings.Contains(out, c.want) {
			t.Errorf("%s: want %q in:\n%s", name, c.want, out)
		}
	}
}

// Control characters in a file can't reach the terminal.
func TestChangesFileTextIsSanitized(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": {Lines: []ports.FileLine{
		{Mark: "+", New: 1, Text: "a\x1b[31mred\x1b]0;title\x07\tb"},
	}}})
	load(t, m, m.loadSelectedNow())
	out := strings.Join(m.changesLines(100, 30), "\n")
	if strings.Contains(out, "\x1b]0;") || strings.Contains(out, "\x07") || strings.Contains(out, "\x1b[31mred") {
		t.Errorf("an escape sequence from the file reached the output: %q", out)
	}
	if !strings.Contains(plain(strings.Split(out, "\n")), "a·[31mred·]0;title·    b") {
		t.Errorf("sanitized text:\n%s", plain(strings.Split(out, "\n")))
	}
}

// Long lines are cut to the pane width and removed/added rows keep their width.
func TestChangesLongLinesTruncated(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": {Lines: []ports.FileLine{
		{Mark: "+", New: 1, Text: strings.Repeat("x", 500)},
		{Mark: " ", Old: 1, New: 2, Text: "short"},
	}}})
	load(t, m, m.loadSelectedNow())
	for i, l := range m.changesLines(60, 30) {
		if w := ansi.StringWidth(l); w > 60 {
			t.Errorf("row %d is %d columns wide", i, w)
		}
	}
}

// R2.S7: a directory row shows no file.
func TestChangesDirectoryShowsNoFile(t *testing.T) {
	m := changesModel(cfile("a/x.go", "M", 1, 0), cfile("a/y.go", "M", 1, 0))
	calls := withTasks(m, map[string]ports.FileView{"a/x.go": numbered(10, 5)})
	load(t, m, m.loadSelectedNow())
	if cmd := m.moveSelection(-1); cmd != nil {
		t.Error("a directory row schedules a load")
	}
	if out := plain(m.changesLines(100, 30)); strings.Contains(out, "line 5") {
		t.Errorf("the previous file is still shown:\n%s", out)
	}
	if len(*calls) != 1 {
		t.Errorf("calls %v", *calls)
	}
}

// ------------------------------------------------- leaving, refresh, finish

func keyMsg(code rune, mod tea.KeyMod) tea.KeyPressMsg { return tea.KeyPressMsg{Code: code, Mod: mod} }

// changesNav is a model on the main screen showing the Changes tab with workspace focus.
func changesNav(files ...ports.ChangedFile) *Model {
	m := changesModel(files...)
	m.screen, m.mode = screenMain, modeNAV
	m.w, m.h = 140, 44
	return m
}

// R8.S1: the prefix key moves focus to the sidebar and the tab stays.
func TestChangesPrefixKeyLeaves(t *testing.T) {
	m := changesNav(cfile("a.go", "M", 1, 0))
	m.Update(keyMsg(']', tea.ModCtrl))
	if m.focus != focusSidebar || m.workspaceTab != tabChanges {
		t.Errorf("focus %v, tab %d", m.focus, m.workspaceTab)
	}
}

// R8.S2: with another prefix key configured, that key leaves and ctrl+] does not.
func TestChangesCustomPrefixKey(t *testing.T) {
	m := changesNav(cfile("a.go", "M", 1, 0))
	m.opts.PrefixKey = "ctrl+\\"
	m.Update(keyMsg(']', tea.ModCtrl))
	if m.focus != focusWorkspace {
		t.Error("ctrl+] left the explorer although the prefix key is ctrl+\\")
	}
	m.Update(keyMsg('\\', tea.ModCtrl))
	if m.focus != focusSidebar {
		t.Error("the configured prefix key did not leave the explorer")
	}
}

// R8.S3: tab and shift+tab leave too.
func TestChangesTabLeaves(t *testing.T) {
	for _, msg := range []tea.KeyPressMsg{keyMsg(tea.KeyTab, 0), keyMsg(tea.KeyTab, tea.ModShift)} {
		m := changesNav(cfile("a.go", "M", 1, 0))
		m.Update(msg)
		if m.focus != focusSidebar {
			t.Errorf("%s did not leave the explorer", msg.String())
		}
	}
}

// R8.S4: in a narrow window the prefix key opens the sidebar drawer, as tab does.
func TestChangesPrefixKeyOpensDrawerWhenNarrow(t *testing.T) {
	m := changesNav(cfile("a.go", "M", 1, 0))
	m.w, m.h = 70, 30
	if !m.narrow() {
		t.Skip("70 columns is not narrow in this layout")
	}
	m.Update(keyMsg(']', tea.ModCtrl))
	if !m.drawerOpen || m.focus != focusSidebar {
		t.Errorf("drawerOpen %v, focus %v", m.drawerOpen, m.focus)
	}
}

// R8.S5: esc keeps clearing a notice and does not leave the explorer.
func TestChangesEscClearsNoticeAndStays(t *testing.T) {
	m := changesNav(cfile("a.go", "M", 1, 0))
	m.notice = "all files viewed"
	m.Update(keyMsg(tea.KeyEscape, 0))
	if m.notice != "" || m.focus != focusWorkspace {
		t.Errorf("notice %q, focus %v", m.notice, m.focus)
	}
}

// ------------------------------------------------------- reference (#116)

// refSessions records what the reference key sends; the embedded interface
// is nil, so any other call panics and shows up in the test.
type refSessions struct {
	Sessions
	views []sessions.View
	refs  []string // "path from-to" per InsertReference
	other []string // anything else typed, pasted or sent as a key
}

func (f *refSessions) LiveViews() []sessions.View { return f.views }
func (f *refSessions) SetVisible(string)          {}
func (f *refSessions) Render(string, bool) (sessions.Frame, bool) {
	return sessions.Frame{}, false
}
func (f *refSessions) InsertReference(_, path string, from, to int) bool {
	if strings.Contains(path, "#") { // stands in for any path the runtime refuses
		return false
	}
	f.refs = append(f.refs, fmt.Sprintf("%s %d-%d", path, from, to))
	return true
}
func (f *refSessions) TypeText(_, text string) { f.other = append(f.other, "type:"+text) }
func (f *refSessions) Paste(_, text string)    { f.other = append(f.other, "paste:"+text) }
func (f *refSessions) SendKey(_ string, k ports.Key) {
	f.other = append(f.other, fmt.Sprintf("key:%q", k.Code))
}

// changesWithSession is changesNav with recording sessions; live adds a live
// session for the task.
func changesWithSession(live bool, files ...ports.ChangedFile) (*Model, *refSessions) {
	fs := &refSessions{}
	if live {
		fs.views = []sessions.View{{ID: "s-1", TaskKey: "T-1", State: session.Running, Live: true}}
	}
	m := changesNav(files...)
	m.opts.Sessions = fs
	m.live = fs.views
	return m, fs
}

// @ on a file row inserts its reference, sends no Enter and leaves the user
// in the session's terminal in TERM mode.
func TestChangesReferenceFile(t *testing.T) {
	m, fs := changesWithSession(true, cfile("internal/a.go", "M", 1, 0), cfile("internal/b.go", "M", 1, 0))
	m.revealAndSelect("internal/b.go")
	m.Update(tea.KeyPressMsg{Code: '@', Text: "@"})
	if len(fs.refs) != 1 || fs.refs[0] != "internal/b.go 0-0" {
		t.Errorf("refs %v", fs.refs)
	}
	if len(fs.other) != 0 {
		t.Errorf("something else was sent: %v", fs.other)
	}
	if m.current != "s-1" || m.mode != modeTERM || m.workspaceTab != tabTerminal {
		t.Errorf("current %q, mode %v, tab %d", m.current, m.mode, m.workspaceTab)
	}
}

// @ on a directory row references the directory.
func TestChangesReferenceDirectory(t *testing.T) {
	m, fs := changesWithSession(true, cfile("internal/a.go", "M", 1, 0), cfile("cmd/main.go", "M", 1, 0))
	m.selectRow(0)
	if i := m.changeRowIndex(); i < 0 || !m.ws.chg.rows[i].Dir {
		t.Fatalf("row 0 is not a directory: %+v", m.ws.chg.rows)
	}
	dir := m.ws.chg.sel
	m.Update(tea.KeyPressMsg{Code: '@', Text: "@"})
	if len(fs.refs) != 1 || fs.refs[0] != dir+"/ 0-0" {
		t.Errorf("refs %v", fs.refs)
	}
}

// Without a live session, @ explains what to do, sends nothing and stays.
func TestChangesReferenceWithoutSession(t *testing.T) {
	m, fs := changesWithSession(false, cfile("a.go", "M", 1, 0))
	m.Update(tea.KeyPressMsg{Code: '@', Text: "@"})
	if len(fs.refs) != 0 || len(fs.other) != 0 {
		t.Errorf("sent refs %v, other %v", fs.refs, fs.other)
	}
	if !strings.Contains(m.notice, "No live session for T-1") || m.mode != modeNAV || m.workspaceTab != tabChanges {
		t.Errorf("notice %q, mode %v, tab %d", m.notice, m.mode, m.workspaceTab)
	}
}

// A path the session refuses sends nothing, explains why and stays in the tab.
func TestChangesReferenceRefused(t *testing.T) {
	m, fs := changesWithSession(true, cfile("c#notes.md", "M", 1, 0))
	m.Update(tea.KeyPressMsg{Code: '@', Text: "@"})
	if len(fs.refs) != 0 || len(fs.other) != 0 {
		t.Errorf("sent refs %v, other %v", fs.refs, fs.other)
	}
	if !strings.Contains(m.notice, "Can't reference c#notes.md") || m.mode != modeNAV || m.workspaceTab != tabChanges {
		t.Errorf("notice %q, mode %v, tab %d", m.notice, m.mode, m.workspaceTab)
	}
}

// reload feeds the model a refreshed list for the open task, as the load command would.
func reload(t *testing.T, m *Model, files ...ports.ChangedFile) {
	t.Helper()
	c := m.ws.changes
	c.Files, c.Totals = files, tasks.TotalsOf(files)
	cmd := m.onWsMsg(wsMsg{key: m.ws.key, tab: tabChanges, changes: c})
	if cmd != nil {
		m.Update(cmd())
	}
}

// R9.S3: a refresh keeps the selected file, the collapsed directories and the scroll position.
func TestChangesRefreshKeepsPlace(t *testing.T) {
	files := []ports.ChangedFile{cfile("a/x.go", "M", 1, 0), cfile("b/y.go", "M", 1, 0), cfile("b/z.go", "M", 1, 0)}
	m := changesModel(files...)
	withTasks(m, map[string]ports.FileView{"b/y.go": numbered(300, 20, 250), "b/z.go": numbered(10, 2), "a/x.go": numbered(10, 2)})
	// Rows: a/, a/x.go, b/, b/y.go, b/z.go. Select b/y.go, collapse a/, scroll its view.
	m.selectRow(3)
	m.ws.chg.collapsed["a"] = true
	m.syncChanges()
	if selected(m) != "b/y.go" {
		t.Fatalf("setup: selected %q (rows %+v)", selected(m), m.ws.chg.rows)
	}
	load(t, m, m.loadSelectedNow())
	press(m, "}")
	m.changesLines(100, 30)
	top := m.ws.chg.fileTop
	if top == 0 {
		t.Fatal("setup: the view did not scroll")
	}

	reload(t, m, files...)
	if selected(m) != "b/y.go" || !m.ws.chg.collapsed["a"] || m.ws.chg.fileTop != top {
		t.Errorf("selected %q, collapsed %v, top %d (was %d)", selected(m), m.ws.chg.collapsed, m.ws.chg.fileTop, top)
	}
}

// R9.S4: when the selected file is no longer changed, the selection moves to the nearest row.
func TestChangesSelectedFileDisappears(t *testing.T) {
	files := []ports.ChangedFile{cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0), cfile("c.go", "M", 1, 0)}
	m := changesModel(files...)
	withTasks(m, map[string]ports.FileView{"a.go": numbered(5, 2), "b.go": numbered(5, 2), "c.go": numbered(5, 2)})
	press(m, "j")
	reload(t, m, files[0], files[2])
	if selected(m) != "c.go" {
		t.Errorf("selected %q, want c.go (the row now at the same place)", selected(m))
	}
	press(m, "G")
	reload(t, m, files[0])
	if selected(m) != "a.go" {
		t.Errorf("selected %q after the last row vanished, want a.go", selected(m))
	}
}

// R6.S4: a viewed file whose changes differ after a refresh loses its mark.
func TestChangesMarkDroppedWhenChangesDiffer(t *testing.T) {
	files := []ports.ChangedFile{cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0)}
	m := changesModel(files...)
	withTasks(m, map[string]ports.FileView{"a.go": numbered(10, 5), "b.go": numbered(10, 5)})
	press(m, "v", "j", "v")
	if m.viewedCount() != 2 {
		t.Fatal("setup")
	}
	// a.go gained a line; b.go is unchanged.
	reload(t, m, cfile("a.go", "M", 2, 0), files[1])
	if got := m.viewedMarks(); len(got) != 1 || got["b.go"].list == "" {
		t.Errorf("marks after the list changed: %v", got)
	}
	// Same counts but different content, for the file on screen: dropped on load.
	m.opts.Tasks.(stubTasks).views["b.go"] = numbered(10, 6)
	load(t, m, m.loadSelectedNow())
	if m.viewedCount() != 0 {
		t.Errorf("mark kept although the content changed: %v", m.viewedMarks())
	}
}

// A marked file that is no longer changed loses its mark.
func TestChangesMarkDroppedWhenFileLeavesTheList(t *testing.T) {
	files := []ports.ChangedFile{cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0)}
	m := changesModel(files...)
	press(m, "v")
	reload(t, m, files[1])
	if len(m.viewedMarks()) != 0 {
		t.Errorf("marks: %v", m.viewedMarks())
	}
}

// ------------------------------------------------------- review feedback

// hostile holds control sequences a repository could put in a name: an OSC
// title, a clipboard write, a screen clear and a newline.
const hostile = "x\x1b]0;pwned\x07\x1b]52;c;aGk=\x07\x1b[2J\nz"

func assertNoControl(t *testing.T, where, out string) {
	t.Helper()
	for _, bad := range []string{"\x1b]", "\x07", "\x1b[2J", "\x1b[H"} {
		if strings.Contains(out, bad) {
			t.Errorf("%s: control sequence %q reached the output", where, bad)
		}
	}
}

// Review 1: names, rename sources, notes, errors and pull request text from the
// repository are cleaned before they are drawn.
func TestChangesHostileNamesAreSanitized(t *testing.T) {
	rename := cfile("dir"+hostile+"/new"+hostile+".go", "R", 0, 0)
	rename.OldPath = "old" + hostile + "/old" + hostile + ".go"
	m := changesModel(rename, cfile("b.go", "M", 1, 0))
	m.ws.pr = &ports.PullRequest{Number: 1, Title: "t" + hostile, State: "OPEN", URL: "https://x/" + hostile,
		Checks: []ports.Check{{Name: "c" + hostile, State: ports.CheckFail}}}
	withTasks(m, map[string]ports.FileView{rename.Path: {Note: "symlink → " + hostile}})
	load(t, m, m.loadSelectedNow())

	wide := m.changesLines(120, 30)
	if len(wide) != 30 {
		t.Fatalf("%d rows: a newline in a name broke the layout", len(wide))
	}
	assertNoControl(t, "tree, separator and note", strings.Join(wide, "\n"))
	assertNoControl(t, "pull request lines", strings.Join(m.prLines(120), "\n"))
	short := m.changesLines(120, 12) // the strip stands in for the tree
	assertNoControl(t, "strip", strings.Join(short, "\n"))
	press(m, "g") // the directory row
	assertNoControl(t, "directory row", strings.Join(m.changesLines(120, 30), "\n"))
	if got := plain(m.changesLines(120, 30)); !strings.Contains(got, "x·]0;pwned·") {
		t.Errorf("the name is not shown with dots in place of control characters:\n%s", got)
	}

	// A load error carries the file name too.
	m2 := changesModel(cfile("a"+hostile, "M", 1, 0))
	withTasks(m2, nil)
	m2.opts.Tasks.(stubTasks).errs["a"+hostile] = errors.New("git diff a" + hostile + ": boom")
	load(t, m2, m2.loadSelectedNow())
	out := strings.Join(m2.changesLines(120, 30), "\n")
	assertNoControl(t, "load error", out)
	if !strings.Contains(plain(strings.Split(out, "\n")), "boom") {
		t.Errorf("the error is missing:\n%s", plain(strings.Split(out, "\n")))
	}
}

// Review 2: a failed refresh keeps the list, the selection and the viewed
// marks, and says so on the pull request line; the next good load clears it.
func TestChangesFailedRefreshKeepsState(t *testing.T) {
	files := []ports.ChangedFile{cfile("a.go", "M", 1, 0), cfile("b.go", "M", 1, 0), cfile("c.go", "M", 1, 0)}
	m := changesModel(files...)
	withTasks(m, map[string]ports.FileView{"a.go": numbered(5, 2), "b.go": numbered(5, 2), "c.go": numbered(5, 2)})
	press(m, "v", "j", "v", "j")
	if selected(m) != "c.go" || m.viewedCount() != 2 {
		t.Fatalf("setup: %q, %d marks", selected(m), m.viewedCount())
	}

	cmd := m.onWsMsg(wsMsg{key: m.ws.key, tab: tabChanges, err: errors.New("git status: index.lock exists" + hostile)})
	if cmd != nil {
		t.Error("a failed refresh loads a file")
	}
	if selected(m) != "c.go" || m.viewedCount() != 2 || len(m.ws.changes.Files) != 3 {
		t.Errorf("state lost: selected %q, %d marks, %d files", selected(m), m.viewedCount(), len(m.ws.changes.Files))
	}
	if m.ws.err[tabChanges] != "" {
		t.Error("the tab shows an error screen instead of the explorer")
	}
	lines := m.changesLines(120, 30)
	out := plain(lines)
	if !strings.Contains(out, "refresh failed: git status: index.lock exists") || !strings.Contains(out, "c.go") {
		t.Errorf("banner or explorer missing:\n%s", out)
	}
	assertNoControl(t, "refresh banner", strings.Join(lines, "\n"))

	reload(t, m, files...) // the next refresh works
	if strings.Contains(plain(m.changesLines(120, 30)), "refresh failed") || m.viewedCount() != 2 || selected(m) != "c.go" {
		t.Errorf("after a good refresh: %q, %d marks\n%s", selected(m), m.viewedCount(), plain(m.changesLines(120, 30)))
	}
}

// The first load failing still shows the error, as before: there is nothing to keep.
func TestChangesFirstLoadErrorShowsError(t *testing.T) {
	m := New(Options{})
	m.workspaceTab, m.ws = tabChanges, newWsState("T-1")
	m.onWsMsg(wsMsg{key: "T-1", tab: tabChanges, err: errors.New("not a git repository")})
	if m.ws.err[tabChanges] != "not a git repository" {
		t.Errorf("err = %q", m.ws.err[tabChanges])
	}
	// Once a load has worked, errors no longer replace the tab.
	m.onWsMsg(wsMsg{key: "T-1", tab: tabChanges, changes: tasks.Changes{Files: []ports.ChangedFile{cfile("a.go", "M", 1, 0)}}})
	m.onWsMsg(wsMsg{key: "T-1", tab: tabChanges, err: errors.New("boom")})
	if m.ws.err[tabChanges] != "" || m.ws.chg.refreshErr != "boom" {
		t.Errorf("err %q, refreshErr %q", m.ws.err[tabChanges], m.ws.chg.refreshErr)
	}
}

// Review 3 (display): files whose lines were not counted show +?, the header
// says some are missing, and opening the file shows its real counts.
func TestChangesUnknownCounts(t *testing.T) {
	big := cfile("big.txt", "?", 0, 0)
	big.CountsUnknown = true
	m := changesModel(cfile("a/x.go", "M", 3, 1), cfile("a/y.txt", "?", 0, 0), big)
	m.ws.changes.Files[1].CountsUnknown = true
	m.ws.changes.Totals = tasks.TotalsOf(m.ws.changes.Files)
	m.syncChanges()
	withTasks(m, map[string]ports.FileView{"big.txt": {Lines: []ports.FileLine{
		{Mark: "+", New: 1, Text: "a"}, {Mark: "+", New: 2, Text: "b"}, {Mark: "+", New: 3, Text: "c"}}}})

	out := plain(m.changesLines(120, 30))
	if !strings.Contains(out, "3 files +3 −1 +?") {
		t.Errorf("header does not mark the missing counts:\n%s", out)
	}
	if !strings.Contains(out, "big.txt") || !strings.Contains(out, "+?") || !strings.Contains(out, "2 files +3 −1 +?") {
		t.Errorf("rows:\n%s", out)
	}
	press(m, "G")
	load(t, m, m.loadSelectedNow())
	if sep := plain(m.changesLines(120, 30)); !strings.Contains(sep, "─ big.txt +3 −0") {
		t.Errorf("the opened file does not show its counts:\n%s", sep)
	}
}

// ------------------------------------------------------------ large files

// largeView is a file over the line limit of the normal view.
func largeView() ports.FileView {
	return ports.FileView{TooLarge: true, Size: 307_000, TotalLines: 8143, LimitLines: 50000, CanLoadWhole: true, CanLoadChanges: true}
}

// key presses a Changes key and returns its command.
func key(m *Model, k string) tea.Cmd {
	_, cmd, _ := m.onChangesKey(k)
	return cmd
}

// A file over the limits says why and offers the keys that load it anyway.
func TestChangesLargeFileOffersLoad(t *testing.T) {
	m := changesModel(cfile("big.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"big.go": largeView()})
	load(t, m, m.loadSelectedNow())
	out := plain(m.changesLines(120, 30))
	for _, want := range []string{"large file (8143 lines, 299.8 KB): over the 50000-line limit", "o load the whole file · c load only its changes"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}

	over := largeView()
	over.CanLoadWhole, over.LimitLines, over.LimitBytes = false, 0, 1<<20
	withTasks(m, map[string]ports.FileView{"big.go": over})
	load(t, m, m.loadSelectedNow())
	out = plain(m.changesLines(120, 30))
	if !strings.Contains(out, "over the 1.0 MB limit") || strings.Contains(out, "o load") || !strings.Contains(out, "c load only its changes") {
		t.Errorf("over the on-demand limit:\n%s", out)
	}
	if cmd := key(m, "o"); cmd != nil {
		t.Error("o loads a file over the on-demand limit")
	}

	// An untracked file has no changes-only view: c is not offered.
	untracked := largeView()
	untracked.CanLoadChanges = false
	withTasks(m, map[string]ports.FileView{"big.go": untracked})
	load(t, m, m.loadSelectedNow())
	if out := plain(m.changesLines(120, 30)); strings.Contains(out, "c load") || !strings.Contains(out, "o load the whole file") {
		t.Errorf("untracked:\n%s", out)
	}
	if cmd := key(m, "c"); cmd != nil {
		t.Error("c loads an untracked file")
	}
}

// o loads the whole file; the choice holds across a refresh and a reselection.
func TestChangesLargeFileLoadWhole(t *testing.T) {
	m := changesModel(cfile("big.go", "M", 1, 0), cfile("small.go", "M", 1, 0))
	whole := numbered(60, 55)
	whole.Mode = ports.ViewWhole
	calls := withTasks(m, map[string]ports.FileView{"big.go": largeView(), "big.go#whole": whole, "small.go": numbered(10, 5)})
	load(t, m, m.loadSelectedNow())
	load(t, m, key(m, "o"))
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "55 + line 55") || strings.Contains(out, "large file") {
		t.Errorf("after o:\n%s", out)
	}
	load(t, m, m.loadSelectedNow()) // r reloads the same way
	press(m, "j")
	load(t, m, m.loadSelectedNow())
	press(m, "k")
	load(t, m, m.loadSelectedNow())
	want := []string{"big.go", "big.go#whole", "big.go#whole", "small.go", "big.go#whole"}
	if fmt.Sprint(*calls) != fmt.Sprint(want) {
		t.Errorf("calls %v, want %v", *calls, want)
	}
	// Another task starts with no choices.
	m.ws = newWsState("T-2")
	if len(m.ws.chg.modes) != 0 {
		t.Errorf("modes leaked to another task: %v", m.ws.chg.modes)
	}
}

// c loads only the changes: gaps show as ⋯, the badge says so, and } jumps
// between the changes.
func TestChangesLargeFileChangesOnly(t *testing.T) {
	m := changesModel(cfile("big.go", "M", 2, 0))
	only := ports.FileView{Mode: ports.ViewChanges, Lines: []ports.FileLine{
		{Mark: ports.MarkGap, Old: 4000, New: 4000},
		{Mark: " ", Old: 4000, New: 4000, Text: "before"},
		{Mark: "+", New: 4001, Text: "first"},
		{Mark: ports.MarkGap, Old: 7000, New: 7001},
		{Mark: " ", Old: 7000, New: 7001, Text: "later"},
		{Mark: "+", New: 7002, Text: "second"},
	}}
	calls := withTasks(m, map[string]ports.FileView{"big.go": largeView(), "big.go#changes": only})
	load(t, m, m.loadSelectedNow())
	load(t, m, key(m, "c"))
	out := plain(m.changesLines(100, 30))
	for _, want := range []string{"⋯", "4001 + first", "7002 + second", "changes only", "change 1/2"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
	if (*calls)[len(*calls)-1] != "big.go#changes" {
		t.Errorf("calls %v", *calls)
	}
	press(m, "}")
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "change 2/2") {
		t.Errorf("after }:\n%s", out)
	}
}

// o and c do nothing on a file that is shown normally.
func TestChangesLargeKeysIgnoredOnNormalFile(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	calls := withTasks(m, map[string]ports.FileView{"a.go": numbered(10, 5)})
	load(t, m, m.loadSelectedNow())
	if key(m, "o") != nil || key(m, "c") != nil || len(*calls) != 1 {
		t.Errorf("o/c acted on a normal file: calls %v", *calls)
	}
}

// A viewed mark survives loading a large file another way: the too-large
// description shows no content, and content loaded in another mode becomes the
// new reference. A real change in that mode still drops it.
func TestChangesLargeFileKeepsViewedMark(t *testing.T) {
	m := changesModel(cfile("big.go", "M", 1, 0))
	only := ports.FileView{Mode: ports.ViewChanges, Lines: []ports.FileLine{{Mark: "+", New: 9000, Text: "x"}}}
	withTasks(m, map[string]ports.FileView{"big.go": largeView(), "big.go#changes": only})
	load(t, m, m.loadSelectedNow())
	press(m, "v")
	load(t, m, key(m, "c"))
	if !m.isViewed(m.ws.changes.Files[0]) {
		t.Fatal("loading only the changes dropped the mark")
	}
	// Back on this task later: the mode is forgotten and the file loads as too large again.
	marks := m.changesViewed
	m.ws = newWsState("T-1")
	m.ws.changes = tasks.Changes{Files: []ports.ChangedFile{cfile("big.go", "M", 1, 0)}}
	m.changesViewed = marks
	m.syncChanges()
	load(t, m, m.loadSelectedNow())
	if !m.isViewed(m.ws.changes.Files[0]) {
		t.Fatal("reloading as too large dropped the mark")
	}
	load(t, m, key(m, "c"))
	only.Lines[0].Text = "changed"
	withTasks(m, map[string]ports.FileView{"big.go": largeView(), "big.go#changes": only})
	m.ws.chg.modes["big.go"] = ports.ViewChanges
	load(t, m, m.loadSelectedNow())
	if m.isViewed(m.ws.changes.Files[0]) {
		t.Error("a real change in the same mode kept the mark")
	}
}

// The separator sits on its own background across the whole width, kept
// through the styled pieces inside it.
func TestChangesSeparatorBand(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 3, 1))
	bg := ansi.Style{}.BackgroundColor(theme.BandBG).String()
	sep := m.changesSeparator(80, 1)
	if got := ansi.StringWidth(sep); got != 80 {
		t.Errorf("separator is %d columns, want 80", got)
	}
	body := strings.TrimSuffix(sep, ansi.ResetStyle)
	if !strings.HasPrefix(sep, bg) || strings.Count(body, ansi.ResetStyle) != strings.Count(body, ansi.ResetStyle+bg) {
		t.Errorf("background not kept across the separator: %q", sep)
	}
}
