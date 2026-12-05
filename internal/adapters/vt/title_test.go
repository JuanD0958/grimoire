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
