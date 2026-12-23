package git

import (
	"bytes"
	"context"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// File modes git reports for symlinks and submodules (gitlinks).
const (
	modeSymlink   = "120000"
	modeSubmodule = "160000"
)

// Limits the file view applies (see FileView): a file over either is not
// shown. The view limits apply when a file is selected; the whole limits when
// the user asks for a large file anyway (ports.ViewWhole). Variables so tests
// can lower them.
var (
	maxViewBytes  int64 = 1 << 20
	maxViewLines        = 50000
	maxWholeBytes int64 = 10 << 20
	maxWholeLines       = 500000
)

// Limits of a changes-only view (ports.ViewChanges): neither version of the
// file may be over maxChangesFileBytes, and the diff over maxChangesOutBytes.
var (
	maxChangesFileBytes int64 = 50 << 20
	maxChangesOutBytes        = 10 << 20
)

// Limits on counting the lines of untracked files for the list: a file over
// maxCountFileBytes is not read, and once untrackedCountBudget bytes have been
// read in one listing the rest are not either. Their counts are shown as
// unknown until the file is opened. Variable so tests can shrink the budget.
const maxCountFileBytes = 64 << 10

var untrackedCountBudget int64 = 16 << 20

// diffBase returns the ref to diff from: the merge-base of the resolved base
// and HEAD, or HEAD when base doesn't resolve.
func (g *CLI) diffBase(ctx context.Context, dir, base string) (from, resolved string, err error) {
	from = "HEAD"
	resolved = g.resolveBase(ctx, dir, base)
	if resolved != "" {
		if from, err = g.run(ctx, dir, "merge-base", resolved, "HEAD"); err != nil {
			return "", "", err
		}
	}
	return from, resolved, nil
}

// ChangedFiles implements ports.Changes.
func (g *CLI) ChangedFiles(ctx context.Context, dir, base string) ([]ports.ChangedFile, string, error) {
	from, resolved, err := g.diffBase(ctx, dir, base)
	if err != nil {
		return nil, "", err
	}
	raw, err := g.runRaw(ctx, dir, "diff", "--raw", "-z", "-M", "--no-color", "--no-ext-diff", from)
	if err != nil {
		return nil, "", err
	}
	nums, err := g.runRaw(ctx, dir, "diff", "--numstat", "-z", "-M", "--no-color", "--no-ext-diff", from)
	if err != nil {
		return nil, "", err
	}
	files := parseRaw(raw)
	counts := parseNumstat(nums)
	for i := range files {
		f := &files[i]
		c, ok := counts[f.Path]
		if ok && f.Kind == ports.KindFile {
			f.Added, f.Removed, f.Binary = c.added, c.removed, c.binary
		}
		f.ModeOnly = f.ModeOnly && ok && c.added == 0 && c.removed == 0 && !c.binary
	}
	untracked, err := g.runRaw(ctx, dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, "", err
	}
	budget := untrackedCountBudget
	for _, p := range strings.Split(string(untracked), "\x00") {
		if p == "" || strings.HasSuffix(p, "/") { // a nested repository
			continue
		}
		files = append(files, untrackedFile(dir, p, &budget))
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, resolved, nil
}

// parseRaw reads `git diff --raw -z` output: ":om nm oid nid S\0path\0", with
// a second path for renames and copies.
func parseRaw(out []byte) []ports.ChangedFile {
	var files []ports.ChangedFile
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		head := string(fields[i])
		if !strings.HasPrefix(head, ":") {
			continue
		}
		meta := strings.Fields(head[1:])
		if len(meta) < 5 || i+1 >= len(fields) {
			continue
		}
		oldMode, newMode, status := meta[0], meta[1], meta[4][:1]
		f := ports.ChangedFile{Status: status, Path: string(fields[i+1]), Kind: ports.KindFile}
		i++
		if status == "R" || status == "C" {
			if i+1 >= len(fields) {
				break
			}
			f.OldPath, f.Path = f.Path, string(fields[i+1])
			i++
		}
		mode := newMode
		if status == "D" {
			mode = oldMode
		}
		switch mode {
		case modeSymlink:
			f.Kind = ports.KindSymlink
		case modeSubmodule:
			f.Kind = ports.KindSubmodule
		}
		// A candidate: confirmed when numstat counts no lines for the path.
		f.ModeOnly = status == "M" && oldMode != newMode
		files = append(files, f)
	}
	return files
}

type lineCount struct {
	added, removed int
	binary         bool
}

// parseNumstat reads `git diff --numstat -z` output, keyed by the new path:
// "added\tremoved\tpath\0", or "added\tremoved\t\0old\0new\0" for renames.
func parseNumstat(out []byte) map[string]lineCount {
	res := map[string]lineCount{}
	fields := bytes.Split(out, []byte{0})
	for i := 0; i < len(fields); i++ {
		parts := strings.SplitN(string(fields[i]), "\t", 3)
		if len(parts) != 3 {
			continue
		}
		path := parts[2]
		if path == "" { // rename: the next two fields are old and new
			if i+2 >= len(fields) {
				break
			}
			path = string(fields[i+2])
			i += 2
		}
		var c lineCount
		if parts[0] == "-" || parts[1] == "-" {
			c.binary = true
		} else {
			c.added, _ = strconv.Atoi(parts[0])
			c.removed, _ = strconv.Atoi(parts[1])
		}
		res[path] = c
	}
	return res
}

// untrackedFile describes an untracked path, counting its lines the way
// numstat would for an added file, as far as the counting limits allow;
// budget is how many bytes this listing may still read.
func untrackedFile(dir, rel string, budget *int64) ports.ChangedFile {
	f := ports.ChangedFile{Path: rel, Status: "?", Kind: ports.KindFile}
	full, err := resolveInside(dir, rel)
	if err != nil {
		return f
	}
	info, err := os.Lstat(full)
	if err != nil {
		return f
	}
	if info.Mode()&os.ModeSymlink != 0 {
		f.Kind = ports.KindSymlink
		return f
	}
	if !info.Mode().IsRegular() {
		return f
	}
	if info.Size() > maxCountFileBytes || info.Size() > *budget {
		f.CountsUnknown = true
		return f
	}
	*budget -= info.Size()
	data, err := readCapped(full, maxCountFileBytes+1)
	if err != nil {
		return f
	}
	if isBinary(data) {
		f.Binary = true
		return f
	}
	f.Added = countLines(data)
	return f
}

// readCapped reads at most n bytes of the file.
func readCapped(path string, n int) ([]byte, error) {
	fh, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = fh.Close() }()
	buf := make([]byte, n)
	got := 0
	for got < n {
		k, err := fh.Read(buf[got:])
		got += k
		if err != nil {
			break
		}
	}
	return buf[:got], nil
}

// isBinary reports a NUL byte in the first 8 KB, as git does.
func isBinary(data []byte) bool {
	if len(data) > 8000 {
		data = data[:8000]
	}
	return bytes.IndexByte(data, 0) >= 0
}

func countLines(data []byte) int {
	if len(data) == 0 {
		return 0
	}
	n := bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		n++
	}
	return n
}
