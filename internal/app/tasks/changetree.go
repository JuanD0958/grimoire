package tasks

import (
	"path"
	"sort"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// TotalsOf sums the counts of files.
func TotalsOf(files []ports.ChangedFile) ChangeTotals {
	t := ChangeTotals{Files: len(files)}
	for _, f := range files {
		t.Added += f.Added
		t.Removed += f.Removed
		if f.CountsUnknown {
			t.Unknown++
		}
	}
	return t
}

// TreeRow is one visible row of the Changes explorer.
type TreeRow struct {
	Depth int
	// Name is what the row shows: a file's base name, or a directory chain
	// such as "internal/app/tasks" when each directory has only one child.
	Name string
	// Path is the file's path, or the deepest directory of a chain (the key
	// used to collapse it).
	Path string
	Dir  bool
	// File indexes the file list for a file row; it is -1 for a directory.
	File int
	// Files, Added and Removed sum everything under a directory row.
	Files, Added, Removed int
	// Unknown is set when a file under a directory row has no line counts.
	Unknown bool
}

type node struct {
	name     string
	path     string
	file     int // index into the list, or -1
	children []*node
	index    map[string]*node
}

// BuildTree arranges files as a directory tree and returns the visible rows
// in display order: directories first, then files, each sorted by name. A
// directory whose path is in collapsed hides what is under it. A chain of
// directories that each have a single directory child is one row.
func BuildTree(files []ports.ChangedFile, collapsed map[string]bool) []TreeRow {
	root := &node{file: -1, index: map[string]*node{}}
	for i, f := range files {
		cur := root
		parts := strings.Split(f.Path, "/")
		for j, part := range parts {
			last := j == len(parts)-1
			child, ok := cur.index[part]
			if !ok || last {
				child = &node{name: part, path: strings.Join(parts[:j+1], "/"), file: -1, index: map[string]*node{}}
				if last {
					child.file = i
				}
				cur.index[part] = child
				cur.children = append(cur.children, child)
			}
			cur = child
		}
	}
	var rows []TreeRow
	var walk func(n *node, depth int)
	walk = func(n *node, depth int) {
		sortNodes(n.children)
		for _, c := range n.children {
			if c.file >= 0 {
				f := files[c.file]
				rows = append(rows, TreeRow{Depth: depth, Name: c.name, Path: c.path, File: c.file, Added: f.Added, Removed: f.Removed})
				continue
			}
			// Compact a chain of directories with a single directory child.
			name := c.name
			for len(c.children) == 1 && c.children[0].file < 0 {
				c = c.children[0]
				name = path.Join(name, c.name)
			}
			row := TreeRow{Depth: depth, Name: name, Path: c.path, Dir: true, File: -1}
			sum(c, files, &row)
			rows = append(rows, row)
			if !collapsed[c.path] {
				walk(c, depth+1)
			}
		}
	}
	walk(root, 0)
	return rows
}

func sum(n *node, files []ports.ChangedFile, row *TreeRow) {
	for _, c := range n.children {
		if c.file >= 0 {
			row.Files++
			row.Added += files[c.file].Added
			row.Removed += files[c.file].Removed
			row.Unknown = row.Unknown || files[c.file].CountsUnknown
			continue
		}
		sum(c, files, row)
	}
}

// sortNodes puts directories before files, then orders by name.
func sortNodes(ns []*node) {
	sort.SliceStable(ns, func(i, j int) bool {
		di, dj := ns[i].file < 0, ns[j].file < 0
		if di != dj {
			return di
		}
		return ns[i].name < ns[j].name
	})
}

// ChangeRuns returns the index of the first line of each run of consecutive
// added or removed lines.
func ChangeRuns(lines []ports.FileLine) []int {
	var runs []int
	in := false
	for i, l := range lines {
		changed := l.Mark == ports.MarkAdded || l.Mark == ports.MarkRemoved
		if changed && !in {
			runs = append(runs, i)
		}
		in = changed
	}
	return runs
}

// NextChange is the first run that starts after line.
func NextChange(runs []int, line int) (int, bool) {
	for _, r := range runs {
		if r > line {
			return r, true
		}
	}
	return 0, false
}

// PrevChange is the last run that starts before line.
func PrevChange(runs []int, line int) (int, bool) {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i] < line {
			return runs[i], true
		}
	}
	return 0, false
}

// ChangeIndex is the index of the last run that starts at or before line, or
// -1 when line is before the first run.
func ChangeIndex(runs []int, line int) int {
	idx := -1
	for i, r := range runs {
		if r > line {
			break
		}
		idx = i
	}
	return idx
}
