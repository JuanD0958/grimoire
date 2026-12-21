package tui

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/JuanD0958/grimoire/internal/ports"
)

func goLines(texts ...string) []ports.FileLine {
	var lines []ports.FileLine
	for i, t := range texts {
		lines = append(lines, ports.FileLine{Mark: ports.MarkSame, Old: i + 1, New: i + 1, Text: t})
	}
	return lines
}

func fgOf(t *testing.T, segs []seg, text string) string {
	t.Helper()
	for _, s := range segs {
		if strings.TrimSpace(s.text) == text {
			if s.fg == nil {
				return "default"
			}
			r, g, b, _ := s.fg.RGBA()
			return fmt.Sprintf("%02x%02x%02x", r>>8, g>>8, b>>8)
		}
	}
	t.Fatalf("no segment %q in %+v", text, segs)
	return ""
}

// R4.S1: a Go file has its keywords, strings and comments colored differently.
func TestHighlightGo(t *testing.T) {
	c := newHLCache()
	hl := c.highlight("main.go", goLines(`func main() {`, `	println("hi") // greet`, `}`))
	if len(hl) != 3 {
		t.Fatalf("%d lines highlighted", len(hl))
	}
	kw, str, com := fgOf(t, hl[0], "func"), fgOf(t, hl[1], `"hi"`), fgOf(t, hl[1], "// greet")
	if kw == str || kw == com || str == com {
		t.Errorf("keyword %s, string %s, comment %s: not distinct", kw, str, com)
	}
	if kw == "default" {
		t.Error("keyword has no color")
	}
}

// R4.S1: added and removed lines keep their marking under the colors.
func TestHighlightKeepsChangeMarking(t *testing.T) {
	c := newHLCache()
	lines := []ports.FileLine{
		{Mark: " ", Old: 1, New: 1, Text: "package a"},
		{Mark: "-", Old: 2, Text: "var x = 1"},
		{Mark: "+", New: 2, Text: `var x = "two"`},
	}
	hl := c.highlight("a.go", lines)
	add, rem := fileRow(lines[2], hl[2], 1, 40), fileRow(lines[1], hl[1], 1, 40)
	if !strings.Contains(ansi.Strip(add), "2 + var x = \"two\"") || !strings.Contains(ansi.Strip(rem), "2 − var x = 1") {
		t.Errorf("rows: %q / %q", ansi.Strip(add), ansi.Strip(rem))
	}
	if ansi.StringWidth(add) != 40 || ansi.StringWidth(rem) != 40 {
		t.Errorf("a changed row is %d / %d columns, want 40", ansi.StringWidth(add), ansi.StringWidth(rem))
	}
	if !strings.Contains(add, "48;2;16;40;29") || !strings.Contains(rem, "48;2;45;20;24") { // the added and removed backgrounds
		t.Errorf("no row background:\n%q\n%q", add, rem)
	}
	if strings.Count(add, "\x1b[") < 6 {
		t.Errorf("no syntax colors in %q", add)
	}
}

// Lexing from the first line keeps a multi-line comment colored throughout,
// and a removed line is colored by the version it came from.
func TestHighlightMultilineAndRemoved(t *testing.T) {
	c := newHLCache()
	hl := c.highlight("a.go", goLines("/* start", "middle", "end */", "var x int"))
	if fgOf(t, hl[1], "middle") != fgOf(t, hl[0], "/* start") {
		t.Errorf("the middle of a block comment is not comment-colored: %+v", hl[1])
	}
	lines := []ports.FileLine{
		{Mark: "-", Old: 1, Text: "/*"},
		{Mark: "-", Old: 2, Text: "var gone int"},
		{Mark: "-", Old: 3, Text: "*/"},
		{Mark: " ", Old: 4, New: 1, Text: "var kept int"},
	}
	hl = c.highlight("b.go", lines)
	if fgOf(t, hl[1], "var gone int") != fgOf(t, hl[0], "/*") {
		t.Errorf("a removed line inside a removed comment: %+v", hl[1])
	}
	if fgOf(t, hl[3], "var") == "default" {
		t.Errorf("the kept line is not colored: %+v", hl[3])
	}
}

// R4.S2: an unknown language is plain text.
func TestHighlightUnknownLanguage(t *testing.T) {
	if hl := newHLCache().highlight("NOTES", goLines("just words")); hl != nil {
		t.Errorf("highlighted an unknown file: %+v", hl)
	}
	m := changesModel(cfile("NOTES", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"NOTES": {Lines: goLines("just words")}})
	load(t, m, m.loadSelectedNow())
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "just words") {
		t.Errorf("plain text not shown:\n%s", out)
	}
}

// R4.S3: a big file is plain text, and showing it stays quick.
func TestHighlightLargeFileIsPlain(t *testing.T) {
	var lines []ports.FileLine
	for i := 1; i <= 4000; i++ {
		l := ports.FileLine{Mark: " ", Old: i, New: i, Text: fmt.Sprintf("func f%d() {}", i)}
		if i == 2000 {
			l.Mark, l.Old = "+", 0
		}
		lines = append(lines, l)
	}
	if hl := newHLCache().highlight("big.go", lines); hl != nil {
		t.Error("a 4000-line file was highlighted")
	}
	m := changesModel(cfile("big.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"big.go": {Lines: lines}})
	start := time.Now()
	load(t, m, m.loadSelectedNow())
	for i := 0; i < 20; i++ {
		m.changesLines(100, 30)
		press(m, "pgdown")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("showing and paging a 4000-line file took %v", d)
	}
	if out := plain(m.changesLines(100, 30)); !strings.Contains(out, "func f") {
		t.Errorf("no text:\n%s", out)
	}
}

// R4.S4: the same content is not lexed again; changed content is.
func TestHighlightCache(t *testing.T) {
	c := newHLCache()
	lines := goLines("package a", "var x int")
	c.highlight("a.go", lines)
	c.highlight("a.go", lines)
	if c.misses != 1 {
		t.Errorf("lexed %d times for the same content, want 1", c.misses)
	}
	c.highlight("a.go", goLines("package a", "var y int"))
	c.highlight("b.go", lines)
	if c.misses != 3 {
		t.Errorf("lexed %d times after two changes, want 3", c.misses)
	}
}

// The load commands share the cache from other goroutines.
func TestHighlightCacheIsSafeForConcurrentUse(t *testing.T) {
	c := newHLCache()
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				c.highlight(fmt.Sprintf("f%d.go", j%4), goLines("package a", fmt.Sprintf("var x%d int", j%3)))
			}
		}(i)
	}
	wg.Wait()
}

// File text with control characters never reaches the output, highlighted or not.
func TestHighlightSanitizesControlCharacters(t *testing.T) {
	m := changesModel(cfile("a.go", "M", 1, 0))
	withTasks(m, map[string]ports.FileView{"a.go": {Lines: []ports.FileLine{
		{Mark: "+", New: 1, Text: "var s = \"a\x1b]0;title\x07b\""},
	}}})
	load(t, m, m.loadSelectedNow())
	out := strings.Join(m.changesLines(100, 30), "\n")
	if strings.Contains(out, "\x1b]0;") || strings.Contains(out, "\x07") {
		t.Errorf("control sequence from the file in the output: %q", out)
	}
}

// R3.S7: stripped of colors, every changed row still shows its symbol.
func TestChangedRowsReadableWithoutColor(t *testing.T) {
	lines := []ports.FileLine{
		{Mark: " ", Old: 1, New: 1, Text: "same"},
		{Mark: "-", Old: 2, Text: "removed"},
		{Mark: "+", New: 2, Text: "added"},
	}
	var rows []string
	for _, l := range lines {
		rows = append(rows, ansi.Strip(fileRow(l, nil, 1, 30)))
	}
	want := []string{"1   same", "2 − removed", "2 + added"}
	for i, w := range want {
		if !strings.HasPrefix(rows[i], w) {
			t.Errorf("row %d = %q, want prefix %q", i, rows[i], w)
		}
	}
}
