package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui"
	"github.com/JuanD0958/grimoire/internal/tui/layout"
)

const termW, termH = 140, 44

// paneCell converts pane-relative cell (x, y) to screen coordinates.
func paneCell(x, y int) (int, int) {
	l := layout.Compute(termW, termH, false)
	return l.SidebarWidth + 1 + x, 1 + 1 + 3 + y
}

func wheel(x, y int, up bool) tea.MouseWheelMsg {
	sx, sy := paneCell(x, y)
	b := tea.MouseWheelDown
	if up {
		b = tea.MouseWheelUp
	}
	return tea.MouseWheelMsg(tea.Mouse{X: sx, Y: sy, Button: b})
}

func TestWheelForwardedToMouseAwareSession(t *testing.T) {
	fs := newFakeSessions()
	fs.scroll = ports.ScrollState{Mouse: true, AltScreen: true}
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(termW, termH))
	startSession(t, tm)
	tm.Send(wheel(5, 3, true))
	tm.Send(wheel(5, 3, false))
	tm.Send(tea.MouseWheelMsg(tea.Mouse{X: 1, Y: 5, Button: tea.MouseWheelUp})) // over the sidebar: ignored
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	fm := tm.FinalModel(t).(*tui.Model)
	if v := fm.View(); v.MouseMode != tea.MouseModeCellMotion || !strings.Contains(v.Content, "wheel scroll · ⌥-drag select") {
		t.Error("mouse not captured (or no hint) for a mouse-aware session")
	}
	fs.mu.Lock()
	defer fs.mu.Unlock()
	if strings.Join(fs.wheels, " ") != "5,3,true 5,3,false" {
		t.Errorf("wheels %v", fs.wheels)
	}
}

func TestGrimoireScrollbackForPlainPrograms(t *testing.T) {
	fs := newFakeSessions()
	fs.scroll = ports.ScrollState{Scrollback: 50}
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(termW, termH))
	startSession(t, tm)
	tm.Send(wheel(2, 2, true))
	waitAll(t, tm, "SCROLLED 3", "3 lines up")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	waitAll(t, tm, "fake pty for")
	tm.Type("x") // a key on the live screen goes to the session
	_ = finalFrame(t, tm)
	if got := fs.typed(); got != "x" {
		t.Errorf("typed %q (esc must not be forwarded while scrolled)", got)
	}
	if len(fs.wheels) != 0 {
		t.Errorf("wheel forwarded to a program without mouse reporting: %v", fs.wheels)
	}
}

func TestNoMouseCaptureWithoutNeed(t *testing.T) {
	fs := newFakeSessions() // alt screen off, no scrollback, no mouse
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(termW, termH))
	startSession(t, tm)
	if err := tm.Quit(); err != nil {
		t.Fatal(err)
	}
	if fm := tm.FinalModel(t).(*tui.Model); fm.View().MouseMode != tea.MouseModeNone {
		t.Error("mouse captured although the session can't use it")
	}
}

func TestShiftPgUpPagesScrollback(t *testing.T) {
	fs := newFakeSessions()
	fs.scroll = ports.ScrollState{Scrollback: 50}
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(termW, termH))
	startSession(t, tm)
	tm.Send(tea.KeyPressMsg{Code: tea.KeyPgUp, Mod: tea.ModShift})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyPgUp, Mod: tea.ModShift}) // clamps at 50
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "SCROLLED 50") || !strings.Contains(frame, "50 lines up") {
		t.Errorf("frame:\n%s", frame)
	}
	if fs.typed() != "" {
		t.Errorf("shift+pgup forwarded: %q", fs.typed())
	}
}
