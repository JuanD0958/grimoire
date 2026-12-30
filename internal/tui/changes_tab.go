package tui

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// changesHint is the Changes tab's hint line; it fits in 80 columns, and the
// other keys are behind `?`.
const changesHint = "↑↓ file · pgup/pgdn scroll · }{ change · v viewed · @ ask · tab back · ? keys"

// stripBelow is the body height under which the tree is replaced by a
// one-line strip.
const stripBelow = 14

// Tree sizing: the default share of the body, the step of + and -, and the
// fewest rows the tree and the file view keep.
const (
	treeDefaultPct = 35
	treeStepPct    = 10
	treeMinRows    = 3
	viewMinRows    = 5
)

// bandRows is the separator's height: the label line with a row of its
// background above and below. A short pane gets the label line only.
const bandRows = 3

// changesLayout is how the Changes tab splits the pane between the tree and the
// file view. It is kept across tasks, in memory only.
type changesLayout struct {
	pct    int  // the tree's share of the body in percent (0 = treeDefaultPct)
	hidden bool // the strip stands in for the tree
	sized  bool // the last render had room for the tree (files, and not a short pane)
	body   int  // body height at the last render, to bound pct on a key
	room   int  // rows for the tree and the file view at the last render
}

// treePct is the tree's share of the body in percent.
func (l changesLayout) treePct() int {
	if l.pct == 0 {
		return treeDefaultPct
	}
	return l.pct
}

// resize grows (dir 1) or shrinks (dir -1) the tree one step and shows it. The
// share stays within what the last render could use, so every press counts.
// With no tree to size (no files, or a short pane) it does nothing, so the
// chosen share is not bent to bounds that don't apply.
func (l *changesLayout) resize(dir int) {
	if !l.sized {
		return
	}
	l.hidden = false
	lo := treeMinRows * 100 / l.body
	hi := ((l.room-viewMinRows)*100 + l.body - 1) / l.body // rounded up, to reach the last row
	l.pct = max(min(l.treePct()+dir*treeStepPct, hi, 100), lo, 1)
}

// viewedMark remembers that a file was marked viewed, and what its changes
// looked like then.
type viewedMark struct {
	list    string         // fingerprint of its entry in the changed-file list
	content string         // hash of the lines shown when it was marked ("" = none seen)
	mode    ports.ViewMode // how those lines were loaded (whole file, or only its changes)
}

// changesState is the Changes tab's explorer state for one task.
type changesState struct {
	sel       string                    // path of the selected row ("" = none)
	collapsed map[string]bool           // directory path -> collapsed
	modes     map[string]ports.ViewMode // path -> how a large file was asked to load (in memory only)
	rows      []tasks.TreeRow           // the visible rows
	top       int                       // first visible tree row

	// loadedOK is set once the list loaded without error; from then on a failed
	// refresh keeps the explorer as it is and only sets refreshErr.
	loadedOK   bool
	refreshErr string

	// The file view of the selected file.
	seq      int             // bumped on every selection or reload; answers for an older one are dropped
	view     *ports.FileView // nil until the first load of this task
	hl       hlLines         // colors for view's lines (nil = plain text)
	viewPath string          // the file view belongs to
	viewErr  string          // why the selected file could not be loaded
	runs     []int           // first line of each change in view
	cur      int             // index in runs of the current change
	fileTop  int             // first visible line of the view
	viewH    int             // rows the view had at the last render
	numW     int             // width of the line-number column
}

// onChangesKey handles the keys of the Changes tab (workspace focus). It
// replaces the shared reader handler for this tab; keys.Changes lists what it
// handles (the drift test checks both sides).
func (m *Model) onChangesKey(k string) (tea.Model, tea.Cmd, bool) {
	st := &m.ws.chg
	if k == m.opts.PrefixKey { // the configured key, like tab: back to the sidebar
		m.toggleFocus()
		return m, m.relayout(), true
	}
	switch k {
	case "j", "down":
		return m, m.moveSelection(1), true
	case "k", "up":
		return m, m.moveSelection(-1), true
	case "g", "home":
		return m, m.selectRow(0), true
	case "G", "end":
		return m, m.selectRow(len(st.rows) - 1), true
	case "left", "h":
		m.setCollapsed(true)
	case "right", "l":
		m.setCollapsed(false)
	case "enter":
		if i := m.changeRowIndex(); i >= 0 && st.rows[i].Dir {
			m.setCollapsed(!st.collapsed[st.rows[i].Path])
		}
	case "pgdown", "space":
		m.scrollFile(max(st.viewH-1, 1))
	case "pgup":
		m.scrollFile(-max(st.viewH-1, 1))
	case "ctrl+d":
		m.scrollFile(max(st.viewH/2, 1))
	case "ctrl+u":
		m.scrollFile(-max(st.viewH/2, 1))
	case "}":
		m.jumpChange(1)
	case "{":
		m.jumpChange(-1)
	case "v":
		m.toggleViewed()
	case "u":
		return m, m.selectNextUnviewed(), true
	case "r":
		return m, m.wsTabCmd(), true
	case "o":
		return m, m.loadLarge(ports.ViewWhole), true
	case "c":
		return m, m.loadLarge(ports.ViewChanges), true
	case "@":
		return m, m.referenceSelected(), true
	case "+", "=":
		m.chgLayout.resize(1)
	case "-":
		m.chgLayout.resize(-1)
	case "m":
		m.chgLayout.hidden = !m.chgLayout.hidden
	default:
		return m, nil, false
	}
	return m, nil, true
}

// referenceSelected puts a reference to the selected file or directory into
// the task's live session prompt, without submitting it, and moves to the
// session so the user can type the question. It never starts a session.
func (m *Model) referenceSelected() tea.Cmd {
	if m.ws.chg.sel == "" || m.opts.Sessions == nil {
		return nil
	}
	id, ok := m.liveFor(m.ws.key)
	if !ok {
		m.setNotice("No live session for "+m.ws.key+"; press enter on the task to start or resume it", false)
		return nil
	}
	ref := m.ws.chg.sel
	if i := m.changeRowIndex(); i >= 0 && m.ws.chg.rows[i].Dir {
		ref += "/"
	}
	if !m.opts.Sessions.InsertReference(id, ref, 0, 0) {
		m.setNotice("Can't reference "+sanitize(ref)+": its name has characters the session can't take", false)
		return nil
	}
	m.attach(id)
	m.mode = modeTERM
	return m.relayout()
}

// loadLarge reloads the selected file in mode, when its view is a too-large
// description that offers mode. The choice is kept for the file until the
// task changes, so a refresh loads it the same way.
func (m *Model) loadLarge(mode ports.ViewMode) tea.Cmd {
	st := &m.ws.chg
	f, ok := m.selectedChange()
	if !ok || st.view == nil || st.viewPath != f.Path || !st.view.TooLarge || !largeOffers(*st.view, mode) {
		return nil
	}
	if st.modes == nil {
		st.modes = map[string]ports.ViewMode{}
	}
	st.modes[f.Path] = mode
	st.view, st.runs = nil, nil // "Loading…" until it answers; a new view opens on its first change
	return m.loadSelectedNow()
}

// largeOffers tells whether the too-large view v can be loaded in mode, as
// the adapter worked it out.
func largeOffers(v ports.FileView, mode ports.ViewMode) bool {
	switch mode {
	case ports.ViewWhole:
		return v.CanLoadWhole
	case ports.ViewChanges:
		return v.CanLoadChanges
	}
	return false
}

// moveSelection moves the selection by d rows, stopping at the ends.
func (m *Model) moveSelection(d int) tea.Cmd {
	i := m.changeRowIndex()
	if i < 0 {
		return nil
	}
	return m.selectRow(i + d)
}

// selectRow selects row i (clamped) and reacts to a new selection.
func (m *Model) selectRow(i int) tea.Cmd {
	st := &m.ws.chg
	if len(st.rows) == 0 {
		return nil
	}
	i = max(min(i, len(st.rows)-1), 0)
	if st.rows[i].Path == st.sel {
		return nil
	}
	st.sel = st.rows[i].Path
	return m.onSelectionChanged()
}

// onSelectionChanged runs when the selected row changes: a file is loaded
// after a short pause, so holding a key doesn't load every file it passes.
func (m *Model) onSelectionChanged() tea.Cmd {
	st := &m.ws.chg
	st.seq++
	if _, ok := m.selectedChange(); !ok {
		st.view, st.viewPath, st.viewErr, st.runs = nil, "", "", nil
		return nil
	}
	key, seq := m.ws.key, st.seq
	return tea.Tick(fileLoadDelay, func(time.Time) tea.Msg { return changeLoadTickMsg{key: key, seq: seq} })
}

// loadSelectedNow loads the selected file without the pause (after the list
// loads or refreshes). The file view on screen stays until the answer comes.
func (m *Model) loadSelectedNow() tea.Cmd {
	st := &m.ws.chg
	st.seq++
	f, ok := m.selectedChange()
	if !ok {
		st.view, st.viewPath, st.viewErr, st.runs = nil, "", "", nil
		return nil
	}
	return m.loadFileCmd(f, st.seq)
}

// setCollapsed collapses (or expands) the selected directory.
func (m *Model) setCollapsed(collapse bool) {
	st := &m.ws.chg
	i := m.changeRowIndex()
	if i < 0 || !st.rows[i].Dir {
		return
	}
	if collapse {
		st.collapsed[st.rows[i].Path] = true
	} else {
		delete(st.collapsed, st.rows[i].Path)
	}
	st.rows = tasks.BuildTree(m.ws.changes.Files, st.collapsed)
}

// toggleViewed marks the selected file viewed, or removes the mark.
func (m *Model) toggleViewed() {
	f, ok := m.selectedChange()
	if !ok {
		return
	}
	marks := m.viewedMarks()
	if m.isViewed(f) {
		delete(marks, f.Path)
		return
	}
	mark := viewedMark{list: fileFP(f)}
	if st := m.ws.chg; st.view != nil && st.viewPath == f.Path && !st.view.TooLarge {
		mark.content, mark.mode = contentHash(st.view.Lines), st.view.Mode
	}
	marks[f.Path] = mark
}

// selectNextUnviewed moves to the next file not marked viewed, in tree order
// and wrapping around, expanding the directories above it.
func (m *Model) selectNextUnviewed() tea.Cmd {
	files := m.ws.changes.Files
	var order []int // file indexes in tree order, with every directory open
	for _, r := range tasks.BuildTree(files, nil) {
		if !r.Dir {
			order = append(order, r.File)
		}
	}
	cur := -1
	if i := m.changeRowIndex(); i >= 0 && !m.ws.chg.rows[i].Dir {
		cur = m.ws.chg.rows[i].File
	}
	start := 0 // a directory row starts the search at its first file
	for n, fi := range order {
		if fi == cur {
			start = n + 1
		}
	}
	for n := range order {
		fi := order[(start+n)%len(order)]
		if fi == cur || m.isViewed(files[fi]) {
			continue
		}
		return m.revealAndSelect(files[fi].Path)
	}
	if cur < 0 || m.isViewed(files[cur]) {
		m.notice = "all files viewed"
	}
	return nil
}

// revealAndSelect expands the directories above path and selects it.
func (m *Model) revealAndSelect(p string) tea.Cmd {
	st := &m.ws.chg
	for dir := range st.collapsed {
		if strings.HasPrefix(p, dir+"/") {
			delete(st.collapsed, dir)
		}
	}
	st.rows = tasks.BuildTree(m.ws.changes.Files, st.collapsed)
	for i, r := range st.rows {
		if r.Path == p {
			return m.selectRow(i)
		}
	}
	return nil
}

// ------------------------------------------------------------ explorer state

// fileFP fingerprints a changed-file entry, to notice that a viewed file changed.
func fileFP(f ports.ChangedFile) string {
	return fmt.Sprintf("%s|%s|%s|%d|%d|%t|%t|%t", f.Status, f.Path, f.OldPath, f.Added, f.Removed, f.Binary, f.ModeOnly, f.CountsUnknown)
}

// viewedMarks is the task's marks, never nil.
func (m *Model) viewedMarks() map[string]viewedMark {
	if m.changesViewed == nil {
		m.changesViewed = map[string]map[string]viewedMark{}
	}
	if m.changesViewed[m.ws.key] == nil {
		m.changesViewed[m.ws.key] = map[string]viewedMark{}
	}
	return m.changesViewed[m.ws.key]
}

// isViewed reports whether f is marked and unchanged since.
func (m *Model) isViewed(f ports.ChangedFile) bool {
	mark, ok := m.viewedMarks()[f.Path]
	return ok && mark.list == fileFP(f)
}

func (m *Model) viewedCount() int {
	n := 0
	for _, f := range m.ws.changes.Files {
		if m.isViewed(f) {
			n++
		}
	}
	return n
}

// syncChanges rebuilds the visible rows after the list loaded or the
// collapsed directories changed, and keeps the selection valid: the same
// path, else the row now at the same position, else the first file. It also
// drops the viewed marks of files whose changes differ now.
func (m *Model) syncChanges() {
	st := &m.ws.chg
	oldIdx := m.changeRowIndex()
	st.rows = tasks.BuildTree(m.ws.changes.Files, st.collapsed)
	m.dropStaleMarks()
	if m.changeRowIndex() >= 0 {
		return
	}
	if oldIdx >= 0 && len(st.rows) > 0 {
		st.sel = st.rows[min(oldIdx, len(st.rows)-1)].Path
		return
	}
	st.sel = ""
	for _, r := range st.rows {
		if !r.Dir {
			st.sel = r.Path
			return
		}
	}
	if len(st.rows) > 0 {
		st.sel = st.rows[0].Path
	}
}

// dropStaleMarks removes the marks of files that are no longer changed or
// whose entry in the list differs from when they were marked.
func (m *Model) dropStaleMarks() {
	marks := m.viewedMarks()
	current := map[string]string{}
	for _, f := range m.ws.changes.Files {
		current[f.Path] = fileFP(f)
	}
	for p, mark := range marks {
		if fp, ok := current[p]; !ok || fp != mark.list {
			delete(marks, p)
		}
	}
}

// changeRowIndex is the index of the selected row, or -1.
func (m *Model) changeRowIndex() int {
	for i, r := range m.ws.chg.rows {
		if r.Path == m.ws.chg.sel {
			return i
		}
	}
	return -1
}

// selectedChange is the selected file's entry, if a file is selected.
func (m *Model) selectedChange() (ports.ChangedFile, bool) {
	if i := m.changeRowIndex(); i >= 0 && !m.ws.chg.rows[i].Dir {
		return m.ws.changes.Files[m.ws.chg.rows[i].File], true
	}
	return ports.ChangedFile{}, false
}

// ----------------------------------------------------------------- rendering

// changesLines renders the Changes tab into exactly body rows: header, pull
// request line, tree (or strip), separator and file view.
func (m *Model) changesLines(w, body int) []string {
	c := m.ws.changes
	m.chgLayout.sized = false // set below once there is a tree to size
	head := []string{m.changesHeader(w)}
	if pr := m.prSummary(w); pr != "" {
		head = append(head, pr)
	}
	if c.Missing {
		return fitRows(append(head, "", theme.Dim.Render("The worktree was removed (task finished?). Nothing to show.")), body)
	}
	if c.Base == "" {
		head = append(head, theme.Warning.Render(truncRight("Base "+c.Task.Worktree.Base+" not found; showing uncommitted changes only.", w)))
	}
	if len(c.Files) == 0 {
		msg := "No changes against " + c.Base
		if c.Base == "" {
			msg = "No changes"
		}
		return fitRows(append(head, "", theme.Dim.Render(msg)), body)
	}
	var tree []string
	treeH := 0 // 0: the strip stands in for the tree
	lay := &m.chgLayout
	short := body < stripBelow
	sep := make([]string, bandRows)
	if short {
		sep = sep[:1]
	}
	lay.body, lay.room = body, body-len(head)-len(sep)
	lay.sized = !short
	if short || lay.hidden {
		tree = []string{m.changesStrip(w)}
	} else {
		treeH = treeHeight(len(m.ws.chg.rows), body, lay.room, lay.treePct())
		tree = m.treeLines(w, treeH)
	}
	for i := range sep {
		sep[i] = onBand("", w)
	}
	sep[len(sep)/2] = m.changesSeparator(w, treeH)
	out := slices.Concat(head, tree, sep)
	viewH := max(body-len(out), 0)
	return fitRows(append(out, m.fileLines(w, viewH)...), body)
}

// treeHeight sizes the tree: pct percent of the body, leaving the file view at
// least viewMinRows of room (the rows below the header), at least treeMinRows,
// and no more than the rows there are.
func treeHeight(rows, body, room, pct int) int {
	return max(1, min(rows, max(treeMinRows, min(body*pct/100, room-viewMinRows))))
}

func (m *Model) changesHeader(w int) string {
	c := m.ws.changes
	left := theme.Info.Render(c.Task.Worktree.Branch) + theme.Dim.Render(" · ") + branchState(c.Branch, c.Task.Worktree.Base, c.Base)
	if len(c.Files) == 0 {
		return ansi.Truncate(left, w, "…")
	}
	right := fmt.Sprintf("%d files ", c.Totals.Files) + theme.Good.Render(fmt.Sprintf("+%d", c.Totals.Added)) + " " +
		theme.Bad.Render(fmt.Sprintf("−%d", c.Totals.Removed))
	if c.Totals.Unknown > 0 {
		right += theme.Dim.Render(" +?") // some files have no counts yet
	}
	right += theme.Dim.Render(fmt.Sprintf(" · %d/%d viewed", m.viewedCount(), c.Totals.Files))
	return spread(left, right, w)
}

// prSummary is the pull request status on one line, with the base the changes
// are against at its right end (the pull request text gives way first).
func (m *Model) prSummary(w int) string {
	var right string
	if base := m.ws.changes.Base; base != "" {
		right = theme.Dim.Render("vs " + base)
	}
	if err := m.ws.chg.refreshErr; err != "" {
		// The explorer stays as it was; the failed refresh takes the pull request's place.
		return spread(theme.Warning.Render(truncRight("refresh failed: "+sanitize(err), max(w-ansi.StringWidth(right)-1, 10))), right, w)
	}
	lines := m.prLines(w)
	if len(lines) == 0 {
		return right
	}
	return spread(lines[0], right, w)
}

// countsText renders "+12 −3" (or "bin"); unknown adds "+?" for files that were
// not counted. plain drops the colors.
func countsText(added, removed int, binary, unknown, plain bool) string {
	if binary {
		if plain {
			return "bin"
		}
		return theme.Dim.Render("bin")
	}
	var out string
	if added != 0 || removed != 0 {
		a, r := fmt.Sprintf("+%d", added), fmt.Sprintf("−%d", removed)
		out = a + " " + r
		if !plain {
			out = theme.Good.Render(a) + " " + theme.Bad.Render(r)
		}
	}
	if unknown {
		q := "+?"
		if !plain {
			q = theme.Dim.Render(q)
		}
		if out != "" {
			out += " "
		}
		out += q
	}
	return out
}

// viewCounts counts the added and removed lines of a whole-file view.
func viewCounts(lines []ports.FileLine) (added, removed int) {
	for _, l := range lines {
		switch l.Mark {
		case ports.MarkAdded:
			added++
		case ports.MarkRemoved:
			removed++
		}
	}
	return added, removed
}

// treeLines renders the visible slice of the tree in exactly h rows, keeping
// the selection in view.
func (m *Model) treeLines(w, h int) []string {
	st := &m.ws.chg
	if i := m.changeRowIndex(); i >= 0 {
		if i < st.top {
			st.top = i
		}
		if i >= st.top+h {
			st.top = i - h + 1
		}
	}
	st.top = max(min(st.top, len(st.rows)-h), 0)
	var out []string
	for i := st.top; i < min(st.top+h, len(st.rows)); i++ {
		out = append(out, m.treeRow(st.rows[i], st.rows[i].Path == st.sel, w))
	}
	return fitRows(out, h)
}

func (m *Model) treeRow(r tasks.TreeRow, selected bool, w int) string {
	indent := strings.Repeat("  ", r.Depth)
	bar := " "
	if selected {
		bar = theme.SelectBar
	}
	var left, right string
	if r.Dir {
		glyph := "▾"
		if m.ws.chg.collapsed[r.Path] {
			glyph = "▸"
		}
		left = indent + glyph + " " + sanitize(r.Name) + "/"
		right = fmt.Sprintf("%d files", r.Files)
		if c := countsText(r.Added, r.Removed, false, r.Unknown, selected); c != "" {
			right += " " + c
		}
	} else {
		f := m.ws.changes.Files[r.File]
		name := sanitize(r.Name)
		if f.OldPath != "" {
			old := path.Base(f.OldPath)
			if path.Dir(f.OldPath) != path.Dir(f.Path) {
				old = f.OldPath
			}
			name = sanitize(old) + " → " + name
		}
		mark := ""
		if m.isViewed(f) {
			mark = " ✓"
		}
		if selected {
			left = indent + f.Status + " " + name + mark
		} else {
			left = indent + statusStyle(f.Status).Render(f.Status) + " " + name + theme.Good.Render(mark)
		}
		right = countsText(f.Added, f.Removed, f.Binary, f.CountsUnknown, selected)
	}
	line := bar + spread(left, right, w-1)
	if selected {
		return theme.Selected.Render(ansi.Truncate(line, w, "…") + strings.Repeat(" ", max(w-ansi.StringWidth(line), 0)))
	}
	return line
}

// changesStrip is the one line that stands in for the tree on a short pane, or
// when the user hid the tree.
func (m *Model) changesStrip(w int) string {
	st := m.ws.chg
	files := 0
	n := 0
	for _, r := range st.rows {
		if r.Dir {
			continue
		}
		files++
		if r.Path == st.sel {
			n = files
		}
	}
	total := len(m.ws.changes.Files)
	if n == 0 {
		return theme.Dim.Render(truncLeft("directory "+sanitize(st.sel), w))
	}
	return theme.Dim.Render(fmt.Sprintf("file %d/%d ", n, total)) + truncLeft(sanitize(st.sel), w-len(fmt.Sprintf("file %d/%d ", n, total)))
}

// changesSeparator is the one line between the tree and the file view: the
// selection's path and counts, and how many tree rows are out of view.
func (m *Model) changesSeparator(w, treeH int) string {
	st := m.ws.chg
	var label string
	if i := m.changeRowIndex(); i >= 0 {
		r := st.rows[i]
		label = theme.Text.Bold(true).Render(sanitize(r.Path))
		if r.Dir {
			label += theme.Dim.Render(fmt.Sprintf(" · %d files ", r.Files)) + countsText(r.Added, r.Removed, false, r.Unknown, false)
		} else {
			f := m.ws.changes.Files[r.File]
			added, removed, unknown := f.Added, f.Removed, f.CountsUnknown
			if unknown && st.view != nil && st.viewPath == f.Path {
				added, removed = viewCounts(st.view.Lines) // the opened file tells its counts
				unknown = false
			}
			if c := countsText(added, removed, f.Binary, unknown, false); c != "" {
				label += " " + c
			}
			label += m.fileBadges()
		}
	}
	var right string
	if treeH > 0 {
		if above, below := st.top, len(st.rows)-(st.top+treeH); above > 0 || below > 0 {
			right = theme.Dim.Render(fmt.Sprintf("↑%d ↓%d", above, max(below, 0)))
		}
	}
	left := theme.Dim.Render("─ ") + label + " "
	if right != "" {
		right = " " + right
	}
	fill := max(w-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
	return onBand(ansi.Truncate(left+theme.Dim.Render(strings.Repeat("─", fill))+right, w, "…"), w)
}

// onBand puts a styled line on the separator's background across w columns.
// Each styled piece ends with a reset, which also clears the background, so the
// background is set again after every reset.
func onBand(line string, w int) string {
	bg := ansi.Style{}.BackgroundColor(theme.BandBG).String()
	pad := strings.Repeat(" ", max(w-ansi.StringWidth(line), 0))
	return bg + strings.ReplaceAll(line, ansi.ResetStyle, ansi.ResetStyle+bg) + pad + ansi.ResetStyle
}
