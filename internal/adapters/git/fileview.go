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
// file of any size the view accepts (maxWholeLines is below it).
const wholeFileContext = "-U1000000"

// changesContext is the unified-diff context of a changes-only view.
const changesContext = "-U3"

// limits are the byte and line limits of a view in mode. A changes-only view
// has no line limit; its byte limit applies to each version of the file.
func limits(mode ports.ViewMode) (bytes int64, lines int) {
	switch mode {
	case ports.ViewWhole:
		return maxWholeBytes, maxWholeLines
	case ports.ViewChanges:
		return maxChangesFileBytes, 0
	}
	return maxViewBytes, maxViewLines
}

// FileView implements ports.Changes.
func (g *CLI) FileView(ctx context.Context, dir, base string, f ports.ChangedFile, mode ports.ViewMode) (ports.FileView, error) {
	if mode == ports.ViewChanges && f.Status == "?" {
		mode = ports.ViewWhole // every line of an untracked file is a change
	}
	v := ports.FileView{Path: f.Path, Mode: mode, Deleted: f.Status == "D"}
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
	maxBytes, maxLines := limits(mode)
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
		if info.Size() > maxBytes {
			return tooLarge(v, info.Size(), countFileLines(full), false), nil
		}
		v.Size = info.Size()
	}
	if f.Status != "A" {
		if size, err := g.blobSize(ctx, dir, from, oldPath); err == nil && size > maxBytes {
			return tooLarge(v, size, 0, false), nil
		}
	}
	if f.Binary {
		v.Binary = true
		return v, nil
	}
	unified := wholeFileContext
	if mode == ports.ViewChanges {
		unified = changesContext
	}
	// Literal pathspecs: a file named ":!x" must not be read as a pathspec.
	args := []string{"--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", unified, "-M", from, "--", f.Path}
	if f.OldPath != "" {
		args = append(args, f.OldPath)
	}
	out, err := g.runRaw(ctx, dir, args...)
	if err != nil {
		return v, err
	}
	if mode == ports.ViewChanges {
		if len(out) > maxChangesOutBytes {
			v.Note = "the changes are too large to show here; use git diff"
			return v, nil
		}
		v.Lines = parseDiff(out, true)
		if len(v.Lines) == 0 {
			v.Note = "no changed lines"
		}
		return v, nil
	}
	v.Lines = parseDiff(out, false)
	switch n := fileLines(v.Lines, v.Deleted); {
	case n > maxLines:
		return tooLarge(v, v.Size, n, true), nil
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

// tooLarge turns v into the description of a file over the limits of its
// mode: over the line limit when byLines, else over the byte limit. Whether
// ViewWhole would load it is only worked out for the normal view; ViewChanges
// is offered unless it is the mode that failed (untrackedView turns it off:
// an untracked file has no changes-only view).
func tooLarge(v ports.FileView, size int64, lines int, byLines bool) ports.FileView {
	v.Lines, v.TooLarge, v.Size, v.TotalLines = nil, true, size, lines
	maxBytes, maxLines := limits(v.Mode)
	if byLines {
		v.LimitLines = maxLines
	} else {
		v.LimitBytes = maxBytes
	}
	if v.Mode == ports.ViewAuto {
		v.CanLoadWhole = size <= maxWholeBytes && lines <= maxWholeLines
	}
	v.CanLoadChanges = v.Mode != ports.ViewChanges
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

// parseDiff turns the hunks of a unified diff into lines. Anything before
// the first "@@" (the headers) and "\ No newline" markers are skipped. With
// gaps, a MarkGap line stands for the unchanged lines left out before each
// hunk (a whole-file diff has one hunk and no gap).
func parseDiff(out []byte, gaps bool) []ports.FileLine {
	var lines []ports.FileLine
	var oldNo, newNo int
	inHunk := false
	for _, raw := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(raw, "@@") {
			oldNo, newNo = hunkStarts(raw)
			inHunk = true
			if gaps && (len(lines) > 0 || oldNo > 1 || newNo > 1) {
				lines = append(lines, ports.FileLine{Mark: ports.MarkGap, Old: oldNo, New: newNo})
			}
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
	maxBytes, maxLines := limits(v.Mode)
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, _ := os.Readlink(full)
		v.Note = "symlink → " + safeText(target)
		return v, nil
	case !info.Mode().IsRegular():
		v.Note = "not a regular file"
		return v, nil
	case info.Size() > maxBytes:
		return untrackedTooLarge(tooLarge(v, info.Size(), countFileLines(full), false)), nil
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
	if len(v.Lines) > maxLines {
		return untrackedTooLarge(tooLarge(v, v.Size, len(v.Lines), true)), nil
	}
	return v, nil
}

// untrackedTooLarge offers no changes-only view: every line of an untracked
// file is a change, so it would load the same whole file.
func untrackedTooLarge(v ports.FileView) ports.FileView {
	v.CanLoadChanges = false
	return v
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
