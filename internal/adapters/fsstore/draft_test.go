package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

const draftWorkflowYAML = `version: 1
id: hot
name: Hot
description: d
workflow_version: 9.9.9
stages: [one]
`

const draftStageYAML = `version: 1
id: one
name: One
skill: one
description: Do the one thing.
outputs: [one.md]
`

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func validDraftFiles() map[string]string {
	return map[string]string{
		"workflow.yaml":              draftWorkflowYAML,
		"stages/one/stage.yaml":      draftStageYAML,
		"stages/one/instructions.md": "do it\n",
	}
}

func newDraft(t *testing.T, extra map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "draft")
	files := validDraftFiles()
	for k, v := range extra {
		files[k] = v
	}
	writeTree(t, dir, files)
	return dir
}

func issuePaths(is []workflow.DraftIssue) string {
	var p []string
	for _, i := range is {
		p = append(p, i.Path)
	}
	return strings.Join(p, ",")
}

func TestReadDraftValid(t *testing.T) {
	d, issues, err := ReadDraft(newDraft(t, nil))
	if err != nil || len(issues) != 0 {
		t.Fatalf("err=%v issues=%v", err, issues)
	}
	if d.ID != "hot" || len(d.Stages) != 1 || d.Stages[0] != "one" {
		t.Errorf("meta: %+v", d)
	}
	if len(d.Snapshot.Files) != 3 {
		t.Errorf("files: %+v", d.Snapshot.Files)
	}
}

func TestReadDraftRejections(t *testing.T) {
	cases := map[string]struct {
		extra map[string]string
		path  string
	}{
		"dotfile":        {map[string]string{".custom.json": `{"custom":true}`}, ".custom.json"},
		"builtin marker": {map[string]string{".builtin.json": `{}`}, ".builtin.json"},
		"nested dot":     {map[string]string{"stages/one/.hidden.md": "x"}, "stages/one/.hidden.md"},
		"protocols":      {map[string]string{"_protocols/p.md": "x"}, "_protocols"},
		"skills":         {map[string]string{"skills/a/SKILL.md": "x"}, "skills"},
		"script":         {map[string]string{"stages/one/run.sh": "x"}, "stages/one/run.sh"},
		"deep":           {map[string]string{"stages/a/b/c.md": "x"}, "stages/a/b"},
		"top level md":   {map[string]string{"README.md": "x"}, "README.md"},
		"extra yaml":     {map[string]string{"stages/one/extra.yaml": "a: 1"}, "stages/one/extra.yaml"},
		"other folder":   {map[string]string{"docs/a.md": "x"}, "docs"},
	}
	for name, c := range cases {
		_, issues, err := ReadDraft(newDraft(t, c.extra))
		if err != nil || len(issues) == 0 {
			t.Errorf("%s: want issues, got %v %v", name, issues, err)
			continue
		}
		if c.path != "" && !strings.Contains(issuePaths(issues), c.path) {
			t.Errorf("%s: issues %v do not name %s", name, issues, c.path)
		}
	}
}

func TestReadDraftExtendsAndOverrides(t *testing.T) {
	for _, key := range []string{"extends: global:software-development", "overrides:\n  stages: {}"} {
		dir := newDraft(t, map[string]string{"workflow.yaml": draftWorkflowYAML + key + "\n"})
		_, issues, err := ReadDraft(dir)
		if err != nil || len(issues) != 1 || issues[0].Path != "workflow.yaml" || !strings.Contains(issues[0].Reason, strings.SplitN(key, ":", 2)[0]) {
			t.Errorf("%q: %v %v", key, issues, err)
		}
	}
}

func TestReadDraftSymlinks(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	// File symlink.
	dir := newDraft(t, nil)
	if err := os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(dir, "stages/one/leak.md")); err != nil {
		t.Fatal(err)
	}
	d, issues, err := ReadDraft(dir)
	if err != nil || !strings.Contains(issuePaths(issues), "stages/one/leak.md") || len(d.Snapshot.Files) != 0 {
		t.Errorf("file symlink: %v %v", issues, err)
	}
	// Directory symlink (stages/ itself) and a loop.
	dir2 := newDraft(t, nil)
	if err := os.RemoveAll(filepath.Join(dir2, "stages")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir2, "stages")); err != nil {
		t.Fatal(err)
	}
	if _, issues, err := ReadDraft(dir2); err != nil || !strings.Contains(issuePaths(issues), "stages") {
		t.Errorf("dir symlink: %v %v", issues, err)
	}
	dir3 := newDraft(t, nil)
	if err := os.Symlink(dir3, filepath.Join(dir3, "stages/one/loop")); err != nil {
		t.Fatal(err)
	}
	if _, issues, err := ReadDraft(dir3); err != nil || !strings.Contains(issuePaths(issues), "stages/one/loop") {
		t.Errorf("loop: %v %v", issues, err)
	}
	// The draft root itself.
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(newDraft(t, nil), link); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadDraft(link); err == nil {
		t.Error("a symlinked draft root must be refused")
	}
}

func TestReadDraftLimits(t *testing.T) {
	big := func(n int) string { return strings.Repeat("a", n) }
	// Exactly at the per-file limit passes; one byte over fails.
	if _, issues, err := ReadDraft(newDraft(t, map[string]string{"stages/one/instructions.md": big(MaxDraftFileBytes)})); err != nil || len(issues) != 0 {
		t.Errorf("file at limit: %v %v", issues, err)
	}
	if _, issues, _ := ReadDraft(newDraft(t, map[string]string{"stages/one/instructions.md": big(MaxDraftFileBytes + 1)})); len(issues) == 0 {
		t.Error("file over the limit must be refused")
	}
	// File count: 3 valid files + extras. 200 passes, 201 fails.
	extra := func(n int) map[string]string {
		m := map[string]string{}
		for i := 0; i < n; i++ {
			m["stages/one/n"+strings.Repeat("x", 1)+string(rune('a'+i%26))+string(rune('a'+i/26))+".md"] = "x"
		}
		return m
	}
	if _, issues, err := ReadDraft(newDraft(t, extra(MaxDraftFiles-3))); err != nil || len(issues) != 0 {
		t.Errorf("200 files: %v %v", issues, err)
	}
	if _, issues, _ := ReadDraft(newDraft(t, extra(MaxDraftFiles-3+1))); len(issues) == 0 {
		t.Error("201 files must be refused")
	}
	// Total size: 9 files of the max size exceed 2 MiB.
	files := map[string]string{}
	for i := 0; i < 9; i++ {
		files["stages/one/b"+string(rune('a'+i))+".md"] = big(MaxDraftFileBytes)
	}
	if _, issues, _ := ReadDraft(newDraft(t, files)); len(issues) == 0 {
		t.Error("total over 2 MiB must be refused")
	}
}

func TestReadDraftReportsAllIssues(t *testing.T) {
	_, issues, _ := ReadDraft(newDraft(t, map[string]string{".a": "x", "b.sh": "x", "_protocols/p.md": "x"}))
	if len(issues) != 3 {
		t.Errorf("want 3 issues, got %v", issues)
	}
	for i := 1; i < len(issues); i++ {
		if issues[i-1].Path > issues[i].Path {
			t.Errorf("issues not sorted: %v", issues)
		}
	}
}

func TestReadDraftBadFolders(t *testing.T) {
	if _, _, err := ReadDraft(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("missing folder must fail")
	}
	file := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ReadDraft(file); err == nil {
		t.Error("a file is not a draft")
	}
	empty := t.TempDir()
	if _, issues, err := ReadDraft(empty); err != nil || len(issues) == 0 {
		t.Errorf("empty folder: %v %v", issues, err)
	}
	bad := newDraft(t, map[string]string{"workflow.yaml": "id: [\n"})
	if _, issues, _ := ReadDraft(bad); len(issues) == 0 || !strings.Contains(issues[0].Reason, "YAML") {
		t.Errorf("bad yaml: %v", issues)
	}
}

func TestReadDraftSnapshotIsIndependent(t *testing.T) {
	dir := newDraft(t, nil)
	d, _, _ := ReadDraft(dir)
	if err := os.WriteFile(filepath.Join(dir, "stages/one/instructions.md"), []byte("changed"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := d.Snapshot.File("stages/one/instructions.md")
	if string(b) != "do it\n" {
		t.Errorf("snapshot followed the live draft: %q", b)
	}
}

func TestReadDraftCaseDuplicates(t *testing.T) {
	dir := newDraft(t, map[string]string{"stages/one/Instructions.md": "x"})
	a, _ := os.Stat(filepath.Join(dir, "stages/one/instructions.md"))
	b, _ := os.Stat(filepath.Join(dir, "stages/one/Instructions.md"))
	if os.SameFile(a, b) {
		t.Skip("case-insensitive filesystem: the two names are one file")
	}
	if _, issues, _ := ReadDraft(dir); len(issues) == 0 {
		t.Error("paths differing only by case must be refused")
	}
}

// M2: names from an untrusted draft never reach the caller with control
// characters in them.
func TestReadDraftIssuesHaveNoControlCharacters(t *testing.T) {
	dir := newDraft(t, map[string]string{"x\x1b[2Jevil.md": "x", "line\nbreak.md": "x"})
	_, issues, err := ReadDraft(dir)
	if err != nil || len(issues) < 2 {
		t.Fatalf("want issues, got %v %v", issues, err)
	}
	for _, i := range issues {
		for _, s := range []string{i.Path, i.Reason, i.String()} {
			for _, r := range s {
				if r < 0x20 || r == 0x7f {
					t.Errorf("control character %q in %q", r, s)
				}
			}
		}
	}
	if !strings.Contains(issues[0].String(), `\x1b`) && !strings.Contains(issues[1].String(), `\x1b`) {
		t.Errorf("the escape must be shown as text: %v", issues)
	}
}
