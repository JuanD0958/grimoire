package tui

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

const (
	// fileLoadDelay is the pause after the last selection change before the
	// file is loaded.
	fileLoadDelay = 80 * time.Millisecond
	// changeLead is how many lines show above a change when it is jumped to.
	changeLead = 3
)

// changeLoadTickMsg fires fileLoadDelay after a selection change.
type changeLoadTickMsg struct {
	key string
	seq int
}

// changeViewMsg carries a loaded file view.
type changeViewMsg struct {
	key  string
	seq  int
	path string
	view ports.FileView
	hl   hlLines // nil = plain text
	err  error
}

// onChangeLoadTick loads the selected file if the selection has settled.
func (m *Model) onChangeLoadTick(msg changeLoadTickMsg) tea.Cmd {
	if msg.key != m.ws.key || msg.seq != m.ws.chg.seq {
		return nil
	}
	if f, ok := m.selectedChange(); ok {
		return m.loadFileCmd(f, msg.seq)
	}
	return nil
}

// loadFileCmd reads f's whole-file view off the UI loop.
func (m *Model) loadFileCmd(f ports.ChangedFile, seq int) tea.Cmd {
	svc, ctx, env, key, cache := m.opts.Tasks, m.ctx, m.env, m.ws.key, m.hl
	if svc == nil || !m.hasEnv {
		return nil
	}
	mode := m.ws.chg.modes[f.Path]
	return func() tea.Msg {
		v, err := svc.FileView(ctx, env, key, f, mode)
		var hl hlLines
		if err == nil && v.Mode != ports.ViewChanges { // pieces of a file don't lex reliably
			hl = cache.highlight(f.Path, v.Lines)
		}
		return changeViewMsg{key: key, seq: seq, path: f.Path, view: v, hl: hl, err: err}
	}
}

// onChangeViewMsg shows a loaded file, unless the selection moved on.
func (m *Model) onChangeViewMsg(msg changeViewMsg) {
	st := &m.ws.chg
	if msg.key != m.ws.key || msg.seq != st.seq {
		return
	}
	if f, ok := m.selectedChange(); !ok || f.Path != msg.path {
		return
	}
	if msg.err != nil {
		st.view, st.viewPath, st.runs, st.viewErr = nil, msg.path, nil, msg.err.Error()
		return
	}
	v := msg.view
	newFile := st.viewPath != msg.path || st.view == nil
	st.view, st.viewPath, st.viewErr, st.hl = &v, msg.path, "", msg.hl
	st.runs = tasks.ChangeRuns(v.Lines)
	m.checkMarkContent(msg.path, v)
	maxNo := 0
	for _, l := range v.Lines {
		maxNo = max(maxNo, l.Old, l.New)
	}
	st.numW = len(strconv.Itoa(maxNo))
	if newFile {
		st.cur = 0
		st.fileTop = 0
		if len(st.runs) > 0 {
			st.fileTop = max(st.runs[0]-changeLead, 0)
		}
	}
}

// checkMarkContent compares a viewed file's content with what was seen when it
// was marked: a different content removes the mark. A too-large view shows no
// content, so it tells nothing; content loaded another way (whole file or
// only its changes) can't be compared, so it becomes the new reference. The
// list fingerprint still drops the mark when the file's counts change.
func (m *Model) checkMarkContent(p string, v ports.FileView) {
	marks := m.viewedMarks()
	mark, ok := marks[p]
	if !ok || v.TooLarge {
		return
	}
	h := contentHash(v.Lines)
	switch {
	case mark.content == "" || mark.mode != v.Mode:
		mark.content, mark.mode = h, v.Mode
		marks[p] = mark
	case mark.content != h:
		delete(marks, p)
	}
}

// scrollFile moves the file view by d lines, within the file.
func (m *Model) scrollFile(d int) {
	st := &m.ws.chg
	if st.view == nil {
		return
	}
	old := st.fileTop
	st.fileTop = max(min(st.fileTop+d, len(st.view.Lines)-st.viewH), 0)
	if st.fileTop != old && len(st.runs) > 0 {
		st.cur = max(tasks.ChangeIndex(st.runs, st.fileTop+changeLead), 0)
	}
}

// jumpChange moves to the next (d=1) or previous (d=-1) change; at either end
// it does nothing.
func (m *Model) jumpChange(d int) {
	st := &m.ws.chg
	n := st.cur + d
	if st.view == nil || n < 0 || n >= len(st.runs) {
		return
	}
	st.cur = n
	st.fileTop = max(min(st.runs[n]-changeLead, len(st.view.Lines)-st.viewH), 0)
}

// fileBadges are the separator's file-specific parts: change n/N and the
// deleted badge.
func (m *Model) fileBadges() string {
	st := m.ws.chg
	if st.view == nil {
		return ""
	}
	var out string
	if n := len(st.runs); n > 0 {
		out += theme.Dim.Render(fmt.Sprintf(" · change %d/%d", st.cur+1, n))
	}
	if st.view.Mode == ports.ViewChanges && !st.view.TooLarge && st.view.Note == "" {
		out += theme.Dim.Render(" · changes only")
	}
	if st.view.Deleted {
		out += theme.Bad.Render(" · deleted")
	}
	return out
}

// fileLines renders the file view in exactly h rows.
func (m *Model) fileLines(w, h int) []string {
	st := &m.ws.chg
	st.viewH = h
	if h <= 0 {
		return nil
	}
	if _, ok := m.selectedChange(); !ok {
		return fitRows([]string{theme.Dim.Render("Select a file to see it here.")}, h)
	}
	switch {
	case st.viewErr != "":
		return fitRows(wrap(theme.Bad.Render(sanitize(st.viewErr)), w), h)
	case st.view == nil:
		return fitRows([]string{theme.Dim.Render("Loading…")}, h)
	}
	v := st.view
	switch {
	case v.Binary:
		return fitRows([]string{theme.Dim.Render("binary file, " + humanSize(v.Size))}, h)
	case v.TooLarge:
		return fitRows(largeLines(*v, w), h)
	case v.Note != "":
		return fitRows(wrap(theme.Dim.Render(sanitize(v.Note)), w), h)
	}
	st.fileTop = max(min(st.fileTop, len(v.Lines)-h), 0)
	out := make([]string, 0, h)
	for i := st.fileTop; i < min(st.fileTop+h, len(v.Lines)); i++ {
		var segs []seg
		if i < len(st.hl) {
			segs = st.hl[i]
		}
		out = append(out, fileRow(v.Lines[i], segs, st.numW, w))
	}
	return fitRows(out, h)
}

// largeLines describes a file over the limits of the mode it was loaded in:
// its size, the limit it is over, and the keys that load it anyway.
func largeLines(v ports.FileView, w int) []string {
	detail := humanSize(v.Size)
	if v.TotalLines > 0 {
		detail = fmt.Sprintf("%d lines, %s", v.TotalLines, detail)
	}
	if v.Size == 0 && v.TotalLines > 0 {
		detail = fmt.Sprintf("%d lines", v.TotalLines)
	}
	limit := ""
	switch {
	case v.LimitLines > 0:
		limit = fmt.Sprintf(": over the %d-line limit", v.LimitLines)
	case v.LimitBytes > 0:
		limit = ": over the " + humanSize(v.LimitBytes) + " limit"
	}
	what := "large file"
	if v.Mode == ports.ViewChanges {
		what = "file too large to diff"
	}
	out := wrap(theme.Warning.Render(what+" ("+detail+")"+limit), w)
	var keys []string
	if largeOffers(v, ports.ViewWhole) {
		keys = append(keys, "o load the whole file")
	}
	if largeOffers(v, ports.ViewChanges) {
		keys = append(keys, "c load only its changes")
	}
	if len(keys) > 0 {
		out = append(out, "", theme.Dim.Render(strings.Join(keys, " · ")))
	}
	return out
}

// fileRow renders one line: its number, a +/− gutter symbol, and the text, with
// a background on added and removed lines. The gutter symbol alone tells them
// apart when the terminal has no colors.
func fileRow(l ports.FileLine, segs []seg, numW, w int) string {
	if l.Mark == ports.MarkGap {
		return theme.Dim.Render(ansi.Truncate(strings.Repeat(" ", numW)+" ⋯", w, ""))
	}
	no, symbol := l.New, " "
	var bg color.Color
	symFG := theme.Muted
	switch l.Mark {
	case ports.MarkAdded:
		symbol, bg, symFG = "+", theme.AddedBG, theme.OK
	case ports.MarkRemoved:
		no, symbol, bg, symFG = l.Old, "−", theme.RemovedBG, theme.Err
	}
	style := func(fg color.Color, bold bool) lipgloss.Style {
		s := lipgloss.NewStyle().Foreground(fg).Bold(bold)
		if bg != nil {
			s = s.Background(bg)
		}
		return s
	}
	gutter := style(theme.Muted, false).Render(fmt.Sprintf("%*d ", numW, no)) + style(symFG, false).Render(symbol) + style(theme.FG, false).Render(" ")
	if len(segs) == 0 {
		segs = []seg{{text: sanitize(l.Text)}}
	}
	row := gutter
	left := max(w-numW-3, 1)
	for _, sg := range segs {
		if left <= 0 {
			break
		}
		text := sg.text
		if ansi.StringWidth(text) > left {
			text = ansi.Truncate(text, left, "…")
		}
		fg := sg.fg
		if fg == nil {
			fg = theme.FG
		}
		row += style(fg, sg.bold).Render(text)
		left -= ansi.StringWidth(text)
	}
	if bg != nil {
		row += style(theme.FG, false).Render(strings.Repeat(" ", max(w-ansi.StringWidth(row), 0)))
	}
	return row
}

// sanitize makes file text safe to print: tabs become spaces, and control
// characters (which could carry terminal escape sequences) become a dot.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t':
			b.WriteString("    ")
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0):
			b.WriteRune('·')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
