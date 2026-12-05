package vt

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// Coding agents set titles like "✳ Fix bug"; a multi-byte title must not
// leak onto the screen (seen in M5 E2E as "commit thise creation").
func TestUTF8TitleDoesNotLeak(t *testing.T) {
	for name, chunks := range map[string][]string{
		"whole": {"\x1b]0;\xe2\x9c\xb3 Hi.txt file creation\x07after"},
		"split": {"\x1b]0;\xe2", "\x9c\xb3 Hi.txt file creation\x07after"},
	} {
		term := Factory{}.NewTerminal(ports.Size{Cols: 40, Rows: 3})
		for _, c := range chunks {
			if _, err := term.Write([]byte(c)); err != nil {
				t.Fatal(err)
			}
		}
		screen := ansi.Strip(term.Render())
		if strings.Contains(screen, "creation") || !strings.Contains(screen, "after") {
			t.Errorf("%s: screen %q", name, screen)
		}
		if got := term.Title(); got != "✳ Hi.txt file creation" {
			t.Errorf("%s: title %q", name, got)
		}
		_ = term.Close()
	}
}

func TestOSCFilter(t *testing.T) {
	var titles []string
	f := oscFilter{title: func(s string) { titles = append(titles, s) }}
	in := []string{
		"a\x1b]0;✳ one\x07b",
		"\x1b]2;two\x1b\\c\x1b",
		"[1mX\x1b]8;;https://ex.com/é\x07link\x1b]8;;\x07",
		"\x1b]10;?\x07", // ASCII query: passed to cvt
		"\x1b]0;three", " parts\x07d",
	}
	var out []byte
	for _, s := range in {
		out = append(out, f.filter([]byte(s))...)
	}
	want := "ab" + "c\x1b[1mX" + "link\x1b]8;;\x07" + "\x1b]10;?\x07" + "d"
	if string(out) != want {
		t.Errorf("out %q\nwant %q", out, want)
	}
	if strings.Join(titles, "|") != "✳ one|two|three parts" {
		t.Errorf("titles %q", titles)
	}
}

func TestScrollbackAndMouse(t *testing.T) {
	term := Factory{}.NewTerminal(ports.Size{Cols: 20, Rows: 3})
	defer term.Close()
	for i := 1; i <= 6; i++ {
		_, _ = term.Write([]byte("line" + string(rune('0'+i)) + "\r\n"))
	}
	st := term.Scroll()
	if st.Mouse || st.AltScreen || st.Scrollback != 4 {
		t.Fatalf("state %+v", st)
	}
	got := strings.Fields(ansi.Strip(term.RenderScrolled(2)))
	if strings.Join(got, ",") != "line3,line4,line5" {
		t.Errorf("scrolled 2: %v", got)
	}
	if got := strings.Fields(ansi.Strip(term.RenderScrolled(99))); got[0] != "line1" {
		t.Errorf("clamped: %v", got)
	}
	// No mouse mode: wheel sends nothing.
	term.SendWheel(1, 1, true)
	// Alt screen + SGR mouse: the wheel is encoded for the program.
	_, _ = term.Write([]byte("\x1b[?1049h\x1b[?1000h\x1b[?1006h"))
	if st := term.Scroll(); !st.Mouse || !st.AltScreen {
		t.Fatalf("state %+v", st)
	}
	done := make(chan string, 1)
	go func() {
		buf := make([]byte, 64)
		n, _ := term.Responses().Read(buf)
		done <- string(buf[:n])
	}()
	term.SendWheel(4, 2, true)
	if got := <-done; got != "\x1b[<64;5;3M" {
		t.Errorf("wheel %q", got)
	}
	_, _ = term.Write([]byte("\x1b[?1000l\x1b[?1049l"))
	if st := term.Scroll(); st.Mouse || st.AltScreen {
		t.Errorf("after reset %+v", st)
	}
}
