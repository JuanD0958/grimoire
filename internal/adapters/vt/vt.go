// Package vt implements ports.Terminal with charm.land/cvt, plus the small
// patches found in the M0 spike (docs/roadmap/M0-report.md):
//   - default colors are seeded so OSC 10/11 queries are always answered;
//   - DECRQM ?2026 reports synchronized output as supported, and frames inside
//     a synchronized update are not rendered (100 ms safety timeout);
//   - Shift+Enter is sent as ESC CR (cvt has no kitty/CSI-u encoding yet);
//   - OSC strings with UTF-8 (e.g. "✳ title") are filtered before cvt (osc.go).
package vt

import (
	"image/color"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// syncTimeout caps how long a synchronized frame can hold back rendering.
const syncTimeout = 100 * time.Millisecond

// Factory creates cvt-backed terminals.
type Factory struct {
	// Foreground/Background are the default colors reported to programs.
	Foreground, Background color.Color
}

var _ ports.TerminalFactory = Factory{}

// NewTerminal implements ports.TerminalFactory.
func (f Factory) NewTerminal(size ports.Size) ports.Terminal {
	fg, bg := f.Foreground, f.Background
	if fg == nil {
		fg = color.RGBA{0xE6, 0xE6, 0xEF, 0xff}
	}
	if bg == nil {
		bg = color.RGBA{0x0B, 0x0B, 0x10, 0xff}
	}
	t := &terminal{emu: cvt.NewEmulator(max(size.Cols, 1), max(size.Rows, 1))}
	t.osc.title = func(s string) { t.title.Store(s) }
	t.emu.SetDefaultForegroundColor(fg)
	t.emu.SetDefaultBackgroundColor(bg)
	t.title.Store("")
	t.emu.SetCallbacks(cvt.Callbacks{
		Title: func(s string) { t.title.Store(s) },
		EnableMode: func(m ansi.Mode) {
			if m == ansi.ModeSynchronizedOutput {
				t.syncSince.Store(time.Now().UnixNano())
			}
		},
		DisableMode: func(m ansi.Mode) {
			if m == ansi.ModeSynchronizedOutput {
				t.syncSince.Store(0)
			}
		},
	})
	// Handlers run newest-first: answer DECRQM for ?2026 ourselves.
	t.emu.RegisterCsiHandler(ansi.Command('?', '$', 'p'), func(params ansi.Params) bool {
		n, _, ok := params.Param(0, 0)
		if !ok || n != 2026 {
			return false
		}
		setting := ansi.ModeReset
		if t.syncSince.Load() != 0 {
			setting = ansi.ModeSet
		}
		t.emu.SendText(ansi.ReportMode(ansi.ModeSynchronizedOutput, setting))
		return true
	})
	return t
}

type terminal struct {
	mu        sync.Mutex
	emu       *cvt.Emulator
	title     atomic.Value
	syncSince atomic.Int64
	osc       oscFilter // guarded by mu
}

// Write feeds program output into the emulator. Query replies generated while
// parsing go to Responses(), which the caller must drain concurrently.
func (t *terminal) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if out := t.osc.filter(p); len(out) > 0 {
		if _, err := t.emu.Write(out); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (t *terminal) Responses() io.Reader { return t.emu }

func (t *terminal) Resize(s ports.Size) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.Resize(max(s.Cols, 1), max(s.Rows, 1))
}

func (t *terminal) Render() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.emu.Render()
}

func (t *terminal) Cursor() ports.Cursor {
	t.mu.Lock()
	defer t.mu.Unlock()
	p := t.emu.CursorPosition()
	return ports.Cursor{X: p.X, Y: p.Y, Visible: !t.emu.CursorHidden()}
}

func (t *terminal) Title() string { return t.title.Load().(string) }

func (t *terminal) InSyncFrame() bool {
	since := t.syncSince.Load()
	return since != 0 && time.Since(time.Unix(0, since)) < syncTimeout
}

// SendKey encodes a key for the program's current modes. Encoding reads the
// emulator modes, so it holds mu; the caller's Responses() drain must never
// block on the program (see app/sessions pump), or this could deadlock.
func (t *terminal) SendKey(k ports.Key) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if k.Code == cvt.KeyEnter && cvt.KeyMod(k.Mod)&cvt.ModShift != 0 {
		t.emu.SendText("\x1b\r")
		return
	}
	t.emu.SendKey(cvt.KeyPressEvent{Code: k.Code, Text: k.Text, Mod: cvt.KeyMod(k.Mod)})
}

// Paste sends text, bracketed if the program enabled bracketed paste.
func (t *terminal) Paste(text string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.emu.Paste(text)
}

func (t *terminal) Close() error { return t.emu.Close() }
