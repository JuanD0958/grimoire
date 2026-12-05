package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/tui/layout"
	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

// wheelLines is how far one wheel notch scrolls Grimoire's own scrollback.
const wheelLines = 3

// scrollView is the Terminal tab's scrollback position for programs that
// don't scroll themselves (main screen, no mouse reporting).
type scrollView struct {
	off  int // lines scrolled up (0 = live screen)
	base int // scrollback length when off was set (keeps the view anchored)
}

// terminalShown reports whether the Terminal tab shows a live session.
func (m *Model) terminalShown() bool {
	if m.screen != screenMain || m.modal != modalNone || m.workspaceTab != tabTerminal {
		return false
	}
	v, ok := m.currentView()
	return ok && v.State.Live()
}

// wantMouse decides whether Grimoire captures the mouse. Only while the
// visible session can use the wheel: it asked for mouse reporting (it
// scrolls itself), or it has main-screen scrollback Grimoire can show.
// Otherwise the terminal keeps native text selection.
func (m *Model) wantMouse() bool {
	if !m.opts.Mouse || !m.terminalShown() {
		return false
	}
	st := m.frame.Scroll
	return st.Mouse || !st.AltScreen && st.Scrollback > 0
}

// paneOrigin is the screen cell of the PTY pane's top-left corner.
func (m *Model) paneOrigin() (x, y int, ok bool) {
	l := m.layout()
	if l.Mode == layout.TooSmall || l.WorkspaceWidth == 0 {
		return 0, 0, false
	}
	return l.SidebarWidth + 1, 1 + 1 + termChromeRows, true
}

// onWheel forwards a wheel notch over the terminal pane to the session, or
// scrolls Grimoire's scrollback view when the program can't scroll itself.
func (m *Model) onWheel(msg tea.MouseWheelMsg) tea.Cmd {
	if !m.terminalShown() {
		return nil
	}
	ev := msg.Mouse()
	up := ev.Button == tea.MouseWheelUp
	if !up && ev.Button != tea.MouseWheelDown {
		return nil // horizontal wheel
	}
	x0, y0, ok := m.paneOrigin()
	x, y := ev.X-x0, ev.Y-y0
	if !ok || x < 0 || y < 0 || x >= m.paneSize.Cols || y >= m.paneSize.Rows {
		return nil
	}
	st := m.frame.Scroll
	switch {
	case st.Mouse:
		m.opts.Sessions.SendWheel(m.current, x, y, up)
	case !st.AltScreen:
		d := wheelLines
		if !up {
			d = -d
		}
		m.scrollBy(d)
	}
	return nil
}

// scrollBy moves Grimoire's scrollback view (positive = up).
func (m *Model) scrollBy(d int) {
	st := m.frame.Scroll
	if st.AltScreen {
		m.scroll = scrollView{}
		return
	}
	m.scroll.off = min(max(m.scroll.off+d, 0), st.Scrollback)
	m.scroll.base = st.Scrollback
}

// anchorScroll keeps a scrolled view on the same lines while new output
// pushes more lines into the scrollback.
func (m *Model) anchorScroll() {
	if m.scroll.off == 0 {
		return
	}
	st := m.frame.Scroll
	if st.AltScreen {
		m.scroll = scrollView{}
		return
	}
	m.scroll.off = min(m.scroll.off+st.Scrollback-m.scroll.base, st.Scrollback)
	m.scroll.base = st.Scrollback
}

// scrolledContent returns the pane content for the current scroll offset.
func (m *Model) scrolledContent() (string, string) {
	if m.scroll.off == 0 {
		return m.frame.Content, ""
	}
	content, ok := m.opts.Sessions.RenderScrolled(m.current, m.scroll.off)
	if !ok {
		return m.frame.Content, ""
	}
	marker := theme.Warning.Render(fmt.Sprintf(" ↑ %d lines up · wheel/shift+pgdn down · esc returns ", m.scroll.off))
	return content, marker
}

// scrollHint is the TERM-mode status hint for scrolling and selecting.
func (m *Model) scrollHint() string {
	if !m.wantMouse() {
		return ""
	}
	sel := m.opts.SelectModifier
	if sel == "" {
		sel = "⌥/⇧"
	}
	return "wheel scroll · " + sel + "-drag select"
}
