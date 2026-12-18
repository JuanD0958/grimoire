package workflow

import (
	"strings"
	"testing"
)

func TestStampVersion(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"replace", "id: a\nworkflow_version: 9.9.9\nname: x\n", "id: a\nworkflow_version: 1.0.0\nname: x\n"},
		{"quoted", "workflow_version: \"2\"\nid: a\n", "workflow_version: 1.0.0\nid: a\n"},
		{"absent", "id: a\n", "id: a\nworkflow_version: 1.0.0\n"},
		{"absent no newline", "id: a", "id: a\nworkflow_version: 1.0.0\n"},
		{"crlf", "id: a\r\nworkflow_version: 3\r\nname: x\r\n", "id: a\r\nworkflow_version: 1.0.0\r\nname: x\r\n"},
		{"last line", "id: a\nworkflow_version: 3", "id: a\nworkflow_version: 1.0.0"},
		{"nested key untouched", "id: a\nx:\n  workflow_version: 5\n", "id: a\nx:\n  workflow_version: 5\nworkflow_version: 1.0.0\n"},
	}
	for _, c := range cases {
		if got := string(StampVersion([]byte(c.in), "1.0.0")); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestContentHash(t *testing.T) {
	a := NewSnapshot([]File{{"workflow.yaml", []byte("id: a\nworkflow_version: 1.0.0\n")}, {"stages/x/stage.yaml", []byte("s")}})
	b := NewSnapshot([]File{{"stages/x/stage.yaml", []byte("s")}, {"workflow.yaml", []byte("id: a\nworkflow_version: 7.1.2\n")}})
	if ContentHash(a) != ContentHash(b) {
		t.Error("hash must ignore order and workflow_version")
	}
	c := a.With("stages/x/stage.yaml", []byte("t"))
	if ContentHash(a) == ContentHash(c) {
		t.Error("hash must change with content")
	}
	d := NewSnapshot([]File{{"workflow.yaml", []byte("id: a\n")}, {"stages/x/stage.yaml", []byte("s")}, {"extra.md", nil}})
	if ContentHash(d) == ContentHash(a) {
		t.Error("hash must change with an added file")
	}
	// A file moved between paths with the same bytes must not collide.
	e := NewSnapshot([]File{{"a.md", []byte("bc")}})
	f := NewSnapshot([]File{{"a.mdb", []byte("c")}})
	if ContentHash(e) == ContentHash(f) {
		t.Error("path/content boundary must be part of the hash")
	}
}

func TestNextVersion(t *testing.T) {
	cases := []struct {
		name      string
		isNew     bool
		installed string
		history   []string
		want      string
	}{
		{"new", true, "", nil, "1.0.0"},
		{"edit", false, "1.0.0", nil, "1.0.1"},
		{"after restore", false, "1.0.3", []string{"1.0.2", "1.0.1", "1.0.0"}, "1.0.4"},
		{"highest in history", false, "1.0.1", []string{"1.2.0"}, "1.2.1"},
		{"non-semver installed", false, "2", nil, "1.0.0"},
		{"non-semver, name taken", false, "2", []string{"1.0.0", "legacy-ab"}, "1.0.1"},
		{"leading zero invalid", false, "01.0.0", nil, "1.0.0"},
		{"suffix invalid", false, "1.0.0-rc1", []string{"1.0.4"}, "1.0.5"},
	}
	for _, c := range cases {
		if got := NextVersion(c.isNew, c.installed, c.history); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestCheckNote(t *testing.T) {
	if n, err := CheckNote("  "); err != nil || n != DefaultNote {
		t.Errorf("empty note: %q %v", n, err)
	}
	if n, err := CheckNote(" fix typo "); err != nil || n != "fix typo" {
		t.Errorf("trim: %q %v", n, err)
	}
	if _, err := CheckNote(strings.Repeat("é", MaxNoteRunes)); err != nil {
		t.Errorf("200 runes must pass: %v", err)
	}
	for _, bad := range []string{strings.Repeat("a", MaxNoteRunes+1), "a\nb", "a\x00b", "a\tb"} {
		if _, err := CheckNote(bad); err == nil {
			t.Errorf("note %q must be refused", bad)
		}
	}
}

func TestHistoryDirName(t *testing.T) {
	if got := HistoryDirName("1.0.3", "sha256:abc"); got != "1.0.3" {
		t.Error(got)
	}
	for _, v := range []string{"", "..", "../x", "a/b", ".hidden", "a b", "2", "1.0.0-rc1", "legacy-x", strings.Repeat("a", 65)} {
		if got := HistoryDirName(v, "sha256:0123456789abcdef"); got != "legacy-01234567" {
			t.Errorf("%q -> %q", v, got)
		}
	}
}

func TestPlanRetention(t *testing.T) {
	mk := func(n int) []HistoryEntry {
		var e []HistoryEntry
		for i := 0; i < n; i++ {
			e = append(e, HistoryEntry{Version: "v" + string(rune('a'+i))})
		}
		return e
	}
	for n, wantDrop := range map[int]int{1: 0, 6: 0, 7: 1, 9: 3} {
		kept, dropped := PlanRetention(mk(n))
		if len(dropped) != wantDrop || len(kept)+len(dropped) != n {
			t.Errorf("n=%d kept=%d dropped=%d", n, len(kept), len(dropped))
		}
		if wantDrop > 0 && dropped[0].Version != mk(n)[6].Version {
			t.Errorf("n=%d: dropped must be the oldest", n)
		}
	}
}

func TestValidHistoryDir(t *testing.T) {
	for _, ok := range []string{"1.0.0", "12.3.45", "legacy-0123abcd"} {
		if !ValidHistoryDir(ok) {
			t.Errorf("%q must be valid", ok)
		}
	}
	for _, bad := range []string{"", "..", "../1.0.0", "1.0", "legacy-", "legacy-XYZ", "legacy-0123456789", "x"} {
		if ValidHistoryDir(bad) {
			t.Errorf("%q must be invalid", bad)
		}
	}
}

func TestSafeText(t *testing.T) {
	cases := map[string]string{
		"plain/path.md":         "plain/path.md",
		"é ü 日本":                "é ü 日本",
		"a\x1b[2Jb":             `a\x1b[2Jb`,
		"a\nb\r\tc":             `a\x0ab\x0d\x09c`,
		"nul\x00":               `nul\x00`,
		"\x7f":                  `\x7f`,
		"bad\xffbyte":           "bad\\ufffdbyte",
		"c1\u0085control":       `c1\x85control`,
		"\u2028line\u2029split": `\u2028line\u2029split`,
		"gpj\u202emd":           `gpj\u202emd`, // right-to-left override
		"zero\u200bwidth":       `zero\u200bwidth`,
		"tag\U000e0041":         `tag\U000e0041`, // tag character, outside the BMP
		"\ufeffbom":             `\ufeffbom`,
	}
	for in, want := range cases {
		if got := SafeText(in); got != want {
			t.Errorf("SafeText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := (DraftIssue{Path: "a\x1bb", Reason: "c\nd"}).String(); got != `a\x1bb: c\x0ad` {
		t.Errorf("String: %q", got)
	}
}
