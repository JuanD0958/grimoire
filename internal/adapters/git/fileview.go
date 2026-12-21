package git

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// maxCountBytes is the largest file whose lines are counted for the "too
// large" description. Variable so tests can lower it.
var maxCountBytes int64 = 50 << 20

// wholeFileContext is the unified-diff context that makes one hunk cover a
// file of any size the view accepts.
const wholeFileContext = "-U1000000"

// FileView implements ports.Changes.
func (g *CLI) FileView(ctx context.Context, dir, base string, f ports.ChangedFile) (ports.FileView, error) {
	v := ports.FileView{Path: f.Path, Deleted: f.Status == "D"}
	switch {
	case f.Status == "?":
		return g.untrackedView(dir, f, v)
	case f.Kind == ports.KindSubmodule:
		return g.submoduleView(ctx, dir, base, f, v)
	case f.Kind == ports.KindSymlink:
		return g.symlinkView(ctx, dir, base, f, v)
	case f.ModeOnly:
		v.Note = "mode change only"
		return v, nil
	}
	from, _, err := g.diffBase(ctx, dir, base)
	if err != nil {
		return v, err
	}
	oldPath := f.Path
	if f.OldPath != "" {
		oldPath = f.OldPath
	}
	// Check the sizes before reading anything: the current file (if any) and
	// the base version (unless the file is new).
	if full, err := resolveInside(dir, f.Path); err != nil {
		if errors.Is(err, errOutside) {
			v.Note = "path is outside the worktree"
			return v, nil
		}
		if f.Status != "D" || !errors.Is(err, fs.ErrNotExist) {
			return v, err
		}
	} else if info, err := os.Lstat(full); err == nil {
		if info.Size() > maxViewBytes {
			return g.tooLarge(v, info.Size(), countFileLines(full)), nil
		}
		v.Size = info.Size()
	}
	if f.Status != "A" {
		if size, err := g.blobSize(ctx, dir, from, oldPath); err == nil && size > maxViewBytes {
			return g.tooLarge(v, size, 0), nil
		}
	}
	if f.Binary {
		v.Binary = true
		return v, nil
	}
	// Literal pathspecs: a file named ":!x" must not be read as a pathspec.
	args := []string{"--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", wholeFileContext, "-M", from, "--", f.Path}
	if f.OldPath != "" {
		args = append(args, f.OldPath)
	}
	out, err := g.runRaw(ctx, dir, args...)
	if err != nil {
		return v, err
	}
	v.Lines = parseWholeFile(out)
	switch n := fileLines(v.Lines, v.Deleted); {
	case n > maxViewLines:
		return g.tooLarge(ports.FileView{Path: f.Path, Deleted: v.Deleted}, v.Size, n), nil
	case len(v.Lines) == 0:
		v.Note = "empty file"
	}
	return v, nil
}

// fileLines is the length of the file itself: its current lines (or, for a
// deleted file, the lines it had), not counting removed lines of an edit.
func fileLines(lines []ports.FileLine, deleted bool) int {
	n := 0
	for _, l := range lines {
		if deleted || l.Mark != ports.MarkRemoved {
			n++
		}
	}
	return n
}

func (g *CLI) tooLarge(v ports.FileView, size int64, lines int) ports.FileView {
	v.Lines, v.TooLarge, v.Size, v.TotalLines = nil, true, size, lines
	return v
}

// blobSize is the size of path at rev.
func (g *CLI) blobSize(ctx context.Context, dir, rev, path string) (int64, error) {
	out, err := g.run(ctx, dir, "cat-file", "-s", rev+":"+path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(out, 10, 64)
}

// parseWholeFile turns the one hunk of a whole-file unified diff into lines.
// Anything before the first "@@" (the headers) and "\ No newline" markers are
// skipped.
func parseWholeFile(out []byte) []ports.FileLine {
	var lines []ports.FileLine
	var oldNo, newNo int
	inHunk := false
	for _, raw := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(raw, "@@") {
			oldNo, newNo = hunkStarts(raw)
			inHunk = true
			continue
		}
		if !inHunk || raw == "" || raw[0] == '\\' {
			continue
		}
		text := strings.TrimSuffix(raw[1:], "\r")
		switch raw[0] {
		case '+':
			lines = append(lines, ports.FileLine{Mark: ports.MarkAdded, New: newNo, Text: text})
			newNo++
		case '-':
			lines = append(lines, ports.FileLine{Mark: ports.MarkRemoved, Old: oldNo, Text: text})
			oldNo++
		case ' ':
			lines = append(lines, ports.FileLine{Mark: ports.MarkSame, Old: oldNo, New: newNo, Text: text})
			oldNo++
			newNo++
		}
	}
	return lines
}

// hunkStarts reads the first old and new line numbers of "@@ -a,b +c,d @@".
func hunkStarts(h string) (oldStart, newStart int) {
	f := strings.Fields(h)
	if len(f) < 3 {
		return 1, 1
	}
	num := func(s string) int {
		s = strings.TrimLeft(s, "+-")
		if i := strings.IndexByte(s, ','); i >= 0 {
			s = s[:i]
		}
		n, _ := strconv.Atoi(s)
		return n
	}
	return max(num(f[1]), 1), max(num(f[2]), 1)
}

// untrackedView shows an untracked file with every line added.
func (g *CLI) untrackedView(dir string, f ports.ChangedFile, v ports.FileView) (ports.FileView, error) {
	full, err := resolveInside(dir, f.Path)
	if err != nil {
		if errors.Is(err, errOutside) {
			v.Note = "path is outside the worktree"
			return v, nil
		}
		return v, err
	}
	info, err := os.Lstat(full)
	if err != nil {
		return v, err
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, _ := os.Readlink(full)
		v.Note = "symlink → " + safeText(target)
		return v, nil
	case !info.Mode().IsRegular():
		v.Note = "not a regular file"
		return v, nil
	case info.Size() > maxViewBytes:
		return g.tooLarge(v, info.Size(), countFileLines(full)), nil
	}
	v.Size = info.Size()
	data, err := os.ReadFile(full)
	if err != nil {
		return v, err
	}
	if isBinary(data) {
		v.Binary = true
		return v, nil
	}
	if len(data) == 0 {
		v.Note = "empty file"
		return v, nil
	}
	text := strings.TrimSuffix(string(data), "\n")
	for i, l := range strings.Split(text, "\n") {
		v.Lines = append(v.Lines, ports.FileLine{Mark: ports.MarkAdded, New: i + 1, Text: strings.TrimSuffix(l, "\r")})
	}
	if len(v.Lines) > maxViewLines {
		return g.tooLarge(ports.FileView{Path: f.Path}, v.Size, len(v.Lines)), nil
	}
	return v, nil
}

// symlinkView shows where a tracked symlink points, without following it.
func (g *CLI) symlinkView(ctx context.Context, dir, base string, f ports.ChangedFile, v ports.FileView) (ports.FileView, error) {
	if full, err := resolveInside(dir, f.Path); err == nil {
		if target, err := os.Readlink(full); err == nil {
			v.Note = "symlink → " + safeText(target)
			return v, nil
		}
	}
	from, _, err := g.diffBase(ctx, dir, base)
	if err != nil {
		return v, err
	}
	old := f.Path
	if f.OldPath != "" {
		old = f.OldPath
	}
	target, err := g.run(ctx, dir, "cat-file", "-p", from+":"+old)
	if err != nil {
		v.Note = "symlink"
		return v, nil
	}
	v.Note = "symlink → " + safeText(target)
	return v, nil
}

// safeText replaces control characters, which a file name or a symlink target
// may contain, with a dot, so a note never carries a terminal escape sequence.
func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return '·'
		}
		return r
	}, s)
}

// submoduleView shows the old and new commit of a submodule pointer.
func (g *CLI) submoduleView(ctx context.Context, dir, base string, f ports.ChangedFile, v ports.FileView) (ports.FileView, error) {
	from, _, err := g.diffBase(ctx, dir, base)
	if err != nil {
		return v, err
	}
	out, err := g.runRaw(ctx, dir, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "--ignore-submodules=none", "-U0", from, "--", f.Path)
	if err != nil {
		return v, err
	}
	oldC, newC := "none", "none"
	for _, l := range strings.Split(string(out), "\n") {
		if c, ok := strings.CutPrefix(l, "-Subproject commit "); ok {
			oldC = c
		}
		if c, ok := strings.CutPrefix(l, "+Subproject commit "); ok {
			newC = c
		}
	}
	v.Note = fmt.Sprintf("submodule: %s → %s", short(oldC), short(newC))
	return v, nil
}

func short(commit string) string {
	if len(commit) > 12 && !strings.HasSuffix(commit, "-dirty") {
		return commit[:12]
	}
	return commit
}

// countFileLines counts the lines of a file by streaming it, so a file over
// the view limit is never held in memory. It returns 0 when unreadable.
func countFileLines(path string) int {
	if info, err := os.Stat(path); err != nil || info.Size() > maxCountBytes {
		return 0 // too big to be worth reading; the size is shown instead
	}
	fh, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer func() { _ = fh.Close() }()
	r := bufio.NewReaderSize(fh, 64*1024)
	n, last := 0, byte('\n')
	buf := make([]byte, 64*1024)
	for {
		k, err := r.Read(buf)
		n += bytes.Count(buf[:k], []byte{'\n'})
		if k > 0 {
			last = buf[k-1]
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				return 0
			}
			break
		}
	}
	if last != '\n' {
		n++
	}
	return n
}
