package tasks

import (
	"reflect"
	"testing"

	"github.com/JuanD0958/grimoire/internal/ports"
)

func cf(path string, added, removed int) ports.ChangedFile {
	return ports.ChangedFile{Path: path, Status: "M", Added: added, Removed: removed, Kind: ports.KindFile}
}

type rowSummary struct {
	depth int
	name  string
	dir   bool
}

func summarize(rows []TreeRow) []rowSummary {
	var out []rowSummary
	for _, r := range rows {
		out = append(out, rowSummary{r.Depth, r.Name, r.Dir})
	}
	return out
}

func TestBuildTreeCompactsSingleChildChains(t *testing.T) {
	files := []ports.ChangedFile{cf("internal/app/tasks/a.go", 3, 1), cf("internal/app/tasks/b.go", 2, 0)}
	rows := BuildTree(files, nil)
	want := []rowSummary{{0, "internal/app/tasks", true}, {1, "a.go", false}, {1, "b.go", false}}
	if !reflect.DeepEqual(summarize(rows), want) {
		t.Fatalf("rows: %+v", summarize(rows))
	}
	if d := rows[0]; d.Path != "internal/app/tasks" || d.Files != 2 || d.Added != 5 || d.Removed != 1 || d.File != -1 {
		t.Errorf("dir row: %+v", d)
	}
	if f := rows[1]; f.File != 0 || f.Path != "internal/app/tasks/a.go" {
		t.Errorf("file row: %+v", f)
	}
}

func TestBuildTreeBranchesDirsFirstSorted(t *testing.T) {
	files := []ports.ChangedFile{
		cf("z.txt", 1, 0), cf("README.md", 1, 0), cf("src/b/y.go", 1, 0), cf("src/a/x.go", 1, 0), cf("src/top.go", 1, 0),
	}
	got := summarize(BuildTree(files, nil))
	want := []rowSummary{
		{0, "src", true},
		{1, "a", true}, {2, "x.go", false},
		{1, "b", true}, {2, "y.go", false},
		{1, "top.go", false},
		{0, "README.md", false}, {0, "z.txt", false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows: %+v", got)
	}
}

func TestBuildTreeCollapsedHidesChildren(t *testing.T) {
	files := []ports.ChangedFile{cf("a/b/x.go", 1, 0), cf("a/c.go", 1, 0), cf("top.go", 1, 0)}
	rows := BuildTree(files, map[string]bool{"a": true})
	want := []rowSummary{{0, "a", true}, {0, "top.go", false}}
	if !reflect.DeepEqual(summarize(rows), want) {
		t.Fatalf("rows: %+v", summarize(rows))
	}
	if rows[0].Files != 2 {
		t.Errorf("a collapsed directory still counts its files: %+v", rows[0])
	}
	// Collapsing a compacted chain uses the deepest directory as the key.
	chain := []ports.ChangedFile{cf("p/q/r/x.go", 1, 0)}
	if rows := BuildTree(chain, map[string]bool{"p/q/r": true}); len(rows) != 1 || rows[0].Name != "p/q/r" {
		t.Errorf("collapsed chain: %+v", rows)
	}
}

func TestBuildTreeEmptyAndSingleFile(t *testing.T) {
	if rows := BuildTree(nil, nil); len(rows) != 0 {
		t.Errorf("empty: %+v", rows)
	}
	rows := BuildTree([]ports.ChangedFile{cf("only.go", 4, 2)}, nil)
	if len(rows) != 1 || rows[0].Dir || rows[0].Added != 4 || rows[0].Removed != 2 {
		t.Errorf("single file: %+v", rows)
	}
}

func TestTotalsOf(t *testing.T) {
	got := TotalsOf([]ports.ChangedFile{cf("a", 12, 3), cf("b", 1, 0), {Path: "c", Binary: true}})
	if got != (ChangeTotals{Files: 3, Added: 13, Removed: 3}) {
		t.Errorf("%+v", got)
	}
}

func lines(marks string) []ports.FileLine {
	var out []ports.FileLine
	for _, m := range marks {
		out = append(out, ports.FileLine{Mark: string(m)})
	}
	return out
}

func TestChangeRuns(t *testing.T) {
	cases := []struct {
		marks string
		want  []int
	}{
		{"", nil},
		{"    ", nil},
		{"  +  ", []int{2}},
		{"-+  --  +", []int{0, 4, 8}},
		{"+++++", []int{0}},
		{"  -+ ", []int{2}}, // a removed and an added line next to each other are one change
		{"  ++", []int{2}},
		{"~ + ~-+ ", []int{2, 5}}, // gaps of a changes-only view are not changes
	}
	for _, c := range cases {
		if got := ChangeRuns(lines(c.marks)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: %v, want %v", c.marks, got, c.want)
		}
	}
}

func TestChangeNavigation(t *testing.T) {
	runs := []int{3, 10, 20}
	if n, ok := NextChange(runs, 3); !ok || n != 10 {
		t.Errorf("next from the first: %d %v", n, ok)
	}
	if n, ok := NextChange(runs, 0); !ok || n != 3 {
		t.Errorf("next from the top: %d %v", n, ok)
	}
	if _, ok := NextChange(runs, 20); ok {
		t.Error("next from the last run found one")
	}
	if p, ok := PrevChange(runs, 10); !ok || p != 3 {
		t.Errorf("prev: %d %v", p, ok)
	}
	if _, ok := PrevChange(runs, 3); ok {
		t.Error("prev from the first run found one")
	}
	for line, want := range map[int]int{0: -1, 3: 0, 9: 0, 10: 1, 25: 2} {
		if got := ChangeIndex(runs, line); got != want {
			t.Errorf("ChangeIndex(%d) = %d, want %d", line, got, want)
		}
	}
	if got := ChangeIndex(nil, 5); got != -1 {
		t.Errorf("no runs: %d", got)
	}
}

// Files whose lines were not counted are reported, not added as zero.
func TestUnknownCountsAreReported(t *testing.T) {
	files := []ports.ChangedFile{cf("a/x.go", 3, 1), {Path: "a/big.txt", Status: "?", Kind: ports.KindFile, CountsUnknown: true}, cf("b.go", 1, 0)}
	if got := TotalsOf(files); got != (ChangeTotals{Files: 3, Added: 4, Removed: 1, Unknown: 1}) {
		t.Errorf("totals %+v", got)
	}
	rows := BuildTree(files, nil)
	if !rows[0].Dir || rows[0].Name != "a" || !rows[0].Unknown || rows[0].Files != 2 || rows[0].Added != 3 {
		t.Errorf("directory a: %+v", rows[0])
	}
	for _, r := range rows {
		if r.Name == "b.go" && r.Unknown {
			t.Errorf("a counted file is marked unknown: %+v", r)
		}
	}
}
