// Command ptypane is the M0 Spike A: a throwaway Bubble Tea v2 app that hosts a
// real program (default: claude) in a PTY, emulated with charm.land/cvt and
// rendered inside a pane next to a fixed 20-column sidebar.
//
// Throwaway code. Do not import from production packages.
//
// Usage:
//
//	go run ./ptypane                       # runs `claude` in the pane
//	go run ./ptypane -- vim                # any command after --
//	go run ./ptypane -record out.bin       # also record raw PTY output
//	go run ./ptypane -snapshot 6s          # headless: run, wait, print screen, exit
//
// Keys: NAV mode (default) → t/Enter = TERM mode, q = quit.
// TERM mode → every key goes to the PTY except the prefix (default ctrl+]).
// prefix Esc = NAV, prefix z = zoom, prefix prefix = literal prefix byte.
package main

import (
	"flag"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/cvt"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

const sidebarWidth = 20

var (
	flagPrefix   = flag.String("prefix", "ctrl+]", "prefix key (tea key string), e.g. ctrl+], ctrl+\\, ctrl+space")
	flagFPS      = flag.Int("fps", 30, "max render rate for the terminal pane")
	flagRecord   = flag.String("record", "", "write raw PTY output to this file")
	flagSnapshot = flag.Duration("snapshot", 0, "headless mode: run for this long, print the screen, exit")
	flagCols     = flag.Int("cols", 100, "headless mode: columns")
	flagRows     = flag.Int("rows", 40, "headless mode: rows")
	flagShots    = flag.String("shots", "", `headless mode: also print the screen at these times, e.g. "3s;8s"`)
	flagSend     = flag.String("send", "", `headless mode: scripted input, e.g. "1s=\r;2s=n" (delay since start = text)`)
)

// session couples a PTY child with its emulator. The emulator is guarded by mu:
// the PTY reader writes into it, the UI renders from it and sends keys through it.
type session struct {
	mu    sync.Mutex
	emu   *cvt.Emulator
	ptmx  *os.File
	cmd   *exec.Cmd
	dirty atomic.Bool
	title atomic.Value // string

	exited   atomic.Bool
	exitCode atomic.Int32

	bytesIn atomic.Int64

	syncSince  atomic.Int64 // unix nanos when ?2026h was seen; 0 = not in a sync frame
	syncFrames atomic.Int64
}

// inSyncFrame reports whether a synchronized update is in progress. A frame
// that stays open longer than 100ms is rendered anyway (spec-recommended timeout).
func (s *session) inSyncFrame() bool {
	t := s.syncSince.Load()
	return t != 0 && time.Since(time.Unix(0, t)) < 100*time.Millisecond
}

func startSession(argv []string, cols, rows int, record io.Writer) (*session, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	if err != nil {
		return nil, err
	}
	s := &session{emu: cvt.NewEmulator(cols, rows), ptmx: ptmx, cmd: cmd}
	// cvt only answers OSC 10/11 color queries when a color is known. Seed a
	// dark default so Claude's theme detection always gets a reply; the TUI
	// replaces it with the outer terminal's real colors when they arrive.
	s.emu.SetDefaultForegroundColor(color.RGBA{0xE6, 0xE6, 0xEF, 0xff})
	s.emu.SetDefaultBackgroundColor(color.RGBA{0x0B, 0x0B, 0x10, 0xff})
	s.title.Store("")
	s.emu.SetCallbacks(cvt.Callbacks{
		Title: func(t string) { s.title.Store(t) },
		// Synchronized output (?2026): don't snapshot a half-drawn frame.
		EnableMode: func(m ansi.Mode) {
			if m == ansi.ModeSynchronizedOutput {
				s.syncSince.Store(time.Now().UnixNano())
				s.syncFrames.Add(1)
			}
		},
		DisableMode: func(m ansi.Mode) {
			if m == ansi.ModeSynchronizedOutput {
				s.syncSince.Store(0)
			}
		},
	})
	// cvt v1.0.0 reports ?2026 as "not recognized" (0) to DECRQM, so programs
	// may not use it. Advertise support ourselves (handlers run newest-first).
	s.emu.RegisterCsiHandler(ansi.Command('?', '$', 'p'), func(params ansi.Params) bool {
		n, _, ok := params.Param(0, 0)
		if !ok || n != 2026 {
			return false
		}
		setting := ansi.ModeReset
		if s.syncSince.Load() != 0 {
			setting = ansi.ModeSet
		}
		_, _ = io.WriteString(ptmx, ansi.ReportMode(ansi.ModeSynchronizedOutput, setting))
		return true
	})

	// Emulator → PTY: encoded keys, pastes and replies to terminal queries.
	// Must always be drained or emu.Write blocks on the first query.
	go func() { _, _ = io.Copy(ptmx, s.emu) }()

	// PTY → emulator.
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if record != nil {
					_, _ = record.Write(buf[:n])
				}
				s.mu.Lock()
				_, _ = s.emu.Write(buf[:n])
				s.mu.Unlock()
				s.bytesIn.Add(int64(n))
				s.dirty.Store(true)
			}
			if err != nil {
				return
			}
		}
	}()

	go func() {
		err := cmd.Wait()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		s.exitCode.Store(int32(code))
		s.exited.Store(true)
		s.dirty.Store(true)
	}()
	return s, nil
}

func (s *session) resize(cols, rows int) {
	if cols < 1 || rows < 1 {
		return
	}
	_ = pty.Setsize(s.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	s.mu.Lock()
	s.emu.Resize(cols, rows)
	s.mu.Unlock()
	s.dirty.Store(true)
}

func (s *session) render() (string, int, int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pos := s.emu.CursorPosition()
	return s.emu.Render(), pos.X, pos.Y, s.emu.CursorHidden()
}

// terminate kills the whole process group (pty.Start uses Setsid, so pgid == pid).
func (s *session) terminate(timeout time.Duration) {
	if s.exited.Load() || s.cmd.Process == nil {
		return
	}
	pgid := -s.cmd.Process.Pid
	for _, sig := range []syscall.Signal{syscall.SIGHUP, syscall.SIGTERM, syscall.SIGKILL} {
		_ = syscall.Kill(pgid, sig)
		deadline := time.Now().Add(timeout)
		for time.Now().Before(deadline) {
			if s.exited.Load() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func (s *session) close() {
	_ = s.ptmx.Close()
	_ = s.emu.Close()
}

// ---------------------------------------------------------------- Bubble Tea

type mode int

const (
	modeNAV mode = iota
	modeTERM
)

type tickMsg time.Time

type model struct {
	s      *session
	argv   []string
	mode   mode
	prefix bool // prefix pressed, waiting for chord key
	zoom   bool
	w, h   int
	paneW  int
	paneH  int

	pane       string // cached rendered pane content
	curX, curY int
	curHidden  bool

	// stats
	frames     int
	renderCost time.Duration
	lastKey    string
	navIdx     int
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(tick(), tea.RequestBackgroundColor, tea.RequestForegroundColor)
}

func tick() tea.Cmd {
	return tea.Tick(time.Second/time.Duration(*flagFPS), func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m *model) layout() {
	sw := sidebarWidth
	if m.zoom {
		sw = 0
	}
	// pane border: 1 col each side, 1 row top/bottom; status bar: 1 row.
	m.paneW = m.w - sw - 2
	m.paneH = m.h - 1 - 2
	m.s.resize(m.paneW, m.paneH)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.layout()
		return m, nil

	case tickMsg:
		if !m.s.inSyncFrame() && m.s.dirty.Swap(false) {
			t0 := time.Now()
			m.pane, m.curX, m.curY, m.curHidden = m.s.render()
			m.renderCost = time.Since(t0)
			m.frames++
		}
		return m, tick()

	case tea.BackgroundColorMsg:
		m.s.mu.Lock()
		m.s.emu.SetDefaultBackgroundColor(msg.Color)
		m.s.mu.Unlock()
		return m, nil

	case tea.ForegroundColorMsg:
		m.s.mu.Lock()
		m.s.emu.SetDefaultForegroundColor(msg.Color)
		m.s.mu.Unlock()
		return m, nil

	case tea.PasteMsg:
		if m.mode == modeTERM {
			m.s.mu.Lock()
			m.s.emu.Paste(msg.Content)
			m.s.mu.Unlock()
		}
		return m, nil

	case tea.KeyPressMsg:
		m.lastKey = msg.String()
		if m.mode == modeNAV {
			return m.updateNAV(msg)
		}
		return m.updateTERM(msg)
	}
	return m, nil
}

func (m *model) updateNAV(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		m.s.terminate(2 * time.Second)
		return m, tea.Quit
	case "t", "enter":
		m.mode = modeTERM
	case "j", "down":
		m.navIdx = min(m.navIdx+1, 2)
	case "k", "up":
		m.navIdx = max(m.navIdx-1, 0)
	case "z":
		m.zoom = !m.zoom
		m.layout()
	}
	return m, nil
}

func (m *model) updateTERM(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.prefix {
		m.prefix = false
		switch k {
		case "esc":
			m.mode = modeNAV
		case "z":
			m.zoom = !m.zoom
			m.layout()
		case *flagPrefix:
			m.sendKey(msg)
		}
		return m, nil
	}
	if k == *flagPrefix {
		m.prefix = true
		return m, nil
	}
	m.sendKey(msg)
	return m, nil
}

// sendKey encodes a key for the PTY. cvt does not yet speak kitty/CSI-u, so
// Shift+Enter is sent as ESC CR (what Claude Code's /terminal-setup configures).
func (m *model) sendKey(msg tea.KeyPressMsg) {
	k := tea.Key(msg)
	if k.Code == tea.KeyEnter && k.Mod&tea.ModShift != 0 {
		_, _ = m.s.ptmx.Write([]byte("\x1b\r"))
		return
	}
	m.s.mu.Lock()
	m.s.emu.SendKey(cvt.KeyPressEvent{Code: k.Code, Text: k.Text, Mod: k.Mod})
	m.s.mu.Unlock()
}

var (
	muted   = lipgloss.Color("#6B6B80")
	accent  = lipgloss.Color("#A78BFA")
	accent2 = lipgloss.Color("#60A5FA")
	okc     = lipgloss.Color("#34D399")
	warn    = lipgloss.Color("#FBBF24")
)

func (m *model) View() tea.View {
	if m.w == 0 {
		return tea.NewView("starting…")
	}
	var v tea.View
	v.AltScreen = true

	borderColor := muted
	if m.mode == modeTERM {
		borderColor = accent
	}
	pane := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).BorderForeground(borderColor).
		Width(m.paneW + 2).Height(m.paneH + 2).MaxHeight(m.paneH + 2).
		Render(m.pane)

	body := pane
	if !m.zoom {
		body = lipgloss.JoinHorizontal(lipgloss.Top, m.sidebar(), pane)
	}

	status := m.statusBar()
	v.SetContent(lipgloss.JoinVertical(lipgloss.Left, body, status))

	if m.mode == modeTERM && !m.curHidden && !m.s.exited.Load() {
		x := m.curX + 1
		if !m.zoom {
			x += sidebarWidth
		}
		v.Cursor = tea.NewCursor(x, m.curY+1)
	}
	return v
}

func (m *model) sidebar() string {
	items := []string{"ESM-123", "ESM-130", "LOCAL-1"}
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Foreground(accent).Bold(true).Render("✦ GRIMOIRE") + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(muted).Render("spike A") + "\n\n")
	for i, it := range items {
		if i == m.navIdx {
			b.WriteString(lipgloss.NewStyle().Foreground(accent).Render("▌") + it + "\n")
		} else {
			b.WriteString(" " + it + "\n")
		}
	}
	b.WriteString("\n" + lipgloss.NewStyle().Foreground(muted).Render("SESSIONS") + "\n")
	glyph := lipgloss.NewStyle().Foreground(okc).Render("●")
	if m.s.exited.Load() {
		glyph = lipgloss.NewStyle().Foreground(muted).Render("◌")
	}
	b.WriteString(glyph + " " + truncate(m.argv[0], sidebarWidth-3) + "\n")
	return lipgloss.NewStyle().Width(sidebarWidth).Height(m.h - 1).MaxHeight(m.h - 1).Render(b.String())
}

func (m *model) statusBar() string {
	modeStr := lipgloss.NewStyle().Foreground(accent2).Bold(true).Render(" NAV ")
	hint := "t/⏎ terminal · z zoom · q quit"
	if m.mode == modeTERM {
		modeStr = lipgloss.NewStyle().Foreground(okc).Bold(true).Render(" TERM ")
		hint = *flagPrefix + " Esc → NAV · " + *flagPrefix + " z zoom"
		if m.prefix {
			hint = lipgloss.NewStyle().Foreground(warn).Render("prefix…")
		}
	}
	exit := ""
	if m.s.exited.Load() {
		exit = fmt.Sprintf(" · exited(%d)", m.s.exitCode.Load())
	}
	stats := fmt.Sprintf("%dx%d · frames %d · sync %d · render %s · in %dKB · key %q%s",
		m.paneW, m.paneH, m.frames, m.s.syncFrames.Load(), m.renderCost.Round(time.Microsecond), m.s.bytesIn.Load()/1024, m.lastKey, exit)
	line := modeStr + " " + hint + "  " + lipgloss.NewStyle().Foreground(muted).Render(stats)
	return lipgloss.NewStyle().MaxWidth(m.w).Render(line)
}

func truncate(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// ------------------------------------------------------------------- main

func main() {
	flag.Parse()
	argv := flag.Args()
	if len(argv) == 0 {
		argv = []string{"claude"}
	}

	var rec io.Writer
	if *flagRecord != "" {
		f, err := os.Create(*flagRecord)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		rec = f
	}

	if *flagSnapshot > 0 {
		os.Exit(snapshot(argv, rec))
	}

	s, err := startSession(argv, 80, 24, rec)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start:", err)
		os.Exit(1)
	}
	defer s.close()

	p := tea.NewProgram(&model{s: s, argv: argv}, tea.WithFPS(*flagFPS))
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// snapshot runs the program headless for *flagSnapshot and prints the screen.
// Used for automated checks (startup render, query replies) without a TUI.
func snapshot(argv []string, rec io.Writer) int {
	t0 := time.Now()
	s, err := startSession(argv, *flagCols, *flagRows, rec)
	if err != nil {
		fmt.Fprintln(os.Stderr, "start:", err)
		return 1
	}
	defer s.close()
	if *flagSend != "" {
		for _, step := range strings.Split(*flagSend, ";") {
			at, text, _ := strings.Cut(step, "=")
			d, err := time.ParseDuration(at)
			if err != nil {
				fmt.Fprintln(os.Stderr, "bad -send step:", step)
				return 1
			}
			text = strings.NewReplacer(`\r`, "\r", `\e`, "\x1b", `\x1d`, "\x1d").Replace(text)
			time.AfterFunc(d, func() { _, _ = s.ptmx.Write([]byte(text)) })
		}
	}
	if *flagShots != "" {
		for _, at := range strings.Split(*flagShots, ";") {
			d, err := time.ParseDuration(at)
			if err != nil {
				fmt.Fprintln(os.Stderr, "bad -shots time:", at)
				return 1
			}
			time.AfterFunc(d, func() {
				s.mu.Lock()
				scr := s.emu.String()
				s.mu.Unlock()
				fmt.Printf("===== shot @%s =====\n%s\n", at, scr)
			})
		}
	}
	var firstOutput time.Duration
	deadline := time.Now().Add(*flagSnapshot)
	for time.Now().Before(deadline) && !s.exited.Load() {
		if firstOutput == 0 && s.bytesIn.Load() > 0 {
			firstOutput = time.Since(t0)
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.mu.Lock()
	screen := s.emu.String()
	alt := s.emu.IsAltScreen()
	s.mu.Unlock()
	fmt.Println(screen)
	fmt.Fprintf(os.Stderr, "--- first output after %s, %d bytes, alt-screen=%v, title=%q, sync-frames=%d, exited=%v\n",
		firstOutput.Round(time.Millisecond), s.bytesIn.Load(), alt, s.title.Load(), s.syncFrames.Load(), s.exited.Load())
	s.terminate(2 * time.Second)
	return 0
}
