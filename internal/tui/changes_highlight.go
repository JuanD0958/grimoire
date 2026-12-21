package tui

import (
	"crypto/sha256"
	"encoding/hex"
	"image/color"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"

	"github.com/JuanD0958/grimoire/internal/ports"
)

const (
	// highlightStyle is the fixed chroma style: the same colors on every
	// machine and in the golden files.
	highlightStyle = "monokai"
	// maxHighlightLines is the file length above which a file is shown as
	// plain text, with its changes still marked.
	maxHighlightLines = 3000
	// highlightCacheSize bounds how many highlighted files are kept.
	highlightCacheSize = 64
)

// seg is a piece of one line with one color (nil = the default text color).
type seg struct {
	text string
	fg   color.Color
	bold bool
}

// hlLines is the highlighted text of a whole-file view: one entry per
// ports.FileLine, in the same order.
type hlLines [][]seg

// hlCache keeps highlighted files by path and content, so going back to a file
// whose content has not changed does not lex it again. It is shared with the
// load commands, which run off the UI loop.
type hlCache struct {
	mu      sync.Mutex
	entries map[string]hlLines
	misses  int // lexed files, for tests
}

func newHLCache() *hlCache { return &hlCache{entries: map[string]hlLines{}} }

// highlight returns the colored lines of a file view, or nil when the file is
// shown as plain text (unknown language, or over maxHighlightLines).
func (c *hlCache) highlight(path string, lines []ports.FileLine) hlLines {
	if newSideLines(lines) > maxHighlightLines {
		return nil
	}
	lexer := lexers.Match(path)
	if lexer == nil {
		return nil
	}
	key := path + "\x00" + contentHash(lines)
	c.mu.Lock()
	if hl, ok := c.entries[key]; ok {
		c.mu.Unlock()
		return hl
	}
	c.mu.Unlock()

	hl := lexView(chroma.Coalesce(lexer), lines)

	c.mu.Lock()
	defer c.mu.Unlock()
	c.misses++
	if len(c.entries) >= highlightCacheSize {
		c.entries = map[string]hlLines{}
	}
	c.entries[key] = hl
	return hl
}

// newSideLines counts the lines of the file itself (not removed lines).
func newSideLines(lines []ports.FileLine) int {
	n := 0
	for _, l := range lines {
		if l.Mark != ports.MarkRemoved {
			n++
		}
	}
	return n
}

func contentHash(lines []ports.FileLine) string {
	h := sha256.New()
	for _, l := range lines {
		h.Write([]byte(l.Mark))
		h.Write([]byte(l.Text))
		h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// lexView lexes the current version of the file (unchanged and added lines)
// and the base version (unchanged and removed lines) separately, then picks
// each line's colors from the version it belongs to. Lexing from the first
// line keeps multi-line comments and strings right.
func lexView(lexer chroma.Lexer, lines []ports.FileLine) hlLines {
	var cur, base []string
	for _, l := range lines {
		t := sanitize(l.Text)
		if l.Mark != ports.MarkRemoved {
			cur = append(cur, t)
		}
		if l.Mark != ports.MarkAdded {
			base = append(base, t)
		}
	}
	curSegs := lexLines(lexer, cur)
	var baseSegs [][]seg
	if len(base) != len(cur) || len(lines) != len(cur) { // there are removed or added lines
		baseSegs = lexLines(lexer, base)
	} else {
		baseSegs = curSegs
	}
	out := make(hlLines, len(lines))
	ci, bi := 0, 0
	for i, l := range lines {
		switch l.Mark {
		case ports.MarkAdded:
			out[i] = pick(curSegs, ci, lines[i].Text)
			ci++
		case ports.MarkRemoved:
			out[i] = pick(baseSegs, bi, lines[i].Text)
			bi++
		default:
			out[i] = pick(curSegs, ci, lines[i].Text)
			ci++
			bi++
		}
	}
	return out
}

// pick returns line n of segs, or the plain text when the lexer lost it.
func pick(segs [][]seg, n int, text string) []seg {
	if n < len(segs) {
		return segs[n]
	}
	return []seg{{text: sanitize(text)}}
}

// lexLines lexes lines joined by newlines and splits the tokens back by line.
// It returns one entry per input line.
func lexLines(lexer chroma.Lexer, lines []string) [][]seg {
	plain := func() [][]seg {
		out := make([][]seg, len(lines))
		for i, l := range lines {
			out[i] = []seg{{text: l}}
		}
		return out
	}
	it, err := lexer.Tokenise(nil, strings.Join(lines, "\n")+"\n")
	if err != nil {
		return plain()
	}
	style := styles.Get(highlightStyle)
	var out [][]seg
	var cur []seg
	for tok := it(); tok != chroma.EOF; tok = it() {
		entry := style.Get(tok.Type)
		var fg color.Color
		if entry.Colour.IsSet() {
			fg = lipgloss.Color(entry.Colour.String())
		}
		parts := strings.Split(tok.Value, "\n")
		for i, p := range parts {
			if p != "" {
				cur = append(cur, seg{text: p, fg: fg, bold: entry.Bold == chroma.Yes})
			}
			if i < len(parts)-1 {
				out = append(out, cur)
				cur = nil
			}
		}
	}
	if cur != nil {
		out = append(out, cur)
	}
	if len(out) < len(lines) {
		return plain() // the lexer dropped text; don't misalign lines
	}
	return out[:len(lines)]
}
