package fsstore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

const lintWords = "Read the inputs, do the work for this stage, write the output file, and stop at a checkpoint so the developer can confirm the result before the next stage starts running."

func put(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func stageYAML(id, skill, extra string) string {
	return "version: 1\nid: " + id + "\nname: " + id + "\nskill: " + skill + "\ndescription: d\ninputs: [ticket.md]\noutputs: [" + id + ".md]\napproval: none\n" + extra
}

// draft writes a clean two-stage workflow under <t.TempDir()>/wf and returns
// the folder.
func draft(t *testing.T, files map[string]string) string {
	t.Helper()
	base := t.TempDir()
	dir := filepath.Join(base, "wf")
	put(t, dir, map[string]string{
		"workflow.yaml":              "version: 1\nid: demo\nname: Demo\nstages: [one, two]\nprotocols: [checkpoints]\n",
		"stages/one/stage.yaml":      stageYAML("one", "one", ""),
		"stages/one/instructions.md": lintWords,
		"stages/two/stage.yaml":      stageYAML("two", "two", ""),
		"stages/two/instructions.md": lintWords,
	})
	put(t, dir, files)
	return dir
}

func lint(t *testing.T, dir string) []workflow.Finding {
	t.Helper()
	in, err := LintLoad(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return workflow.Lint(in)
}

func find(fs []workflow.Finding, rule, stage string) *workflow.Finding {
	for i := range fs {
		if fs[i].Rule == rule && fs[i].Stage == stage {
			return &fs[i]
		}
	}
	return nil
}

func TestLintLoadClean(t *testing.T) {
	if got := lint(t, draft(t, nil)); len(got) != 0 {
		t.Fatalf("clean draft has findings: %+v", got)
	}
}

func TestLintLoadFindings(t *testing.T) {
	big := strings.Repeat("x ", MaxLintFileSize/2+10)
	cases := []struct {
		name     string
		rule     string
		stage    string
		sev      workflow.Severity
		contains string
		files    map[string]string
		setup    func(t *testing.T, dir string)
	}{
		{name: "missing stage folder", rule: "missing-stage", stage: "two", sev: workflow.SeverityError, contains: "does not exist",
			setup: func(t *testing.T, dir string) { _ = os.RemoveAll(filepath.Join(dir, "stages/two")) }},
		{name: "missing stage.yaml", rule: "missing-stage", stage: "two", sev: workflow.SeverityError, contains: "stage.yaml does not exist",
			setup: func(t *testing.T, dir string) { _ = os.Remove(filepath.Join(dir, "stages/two/stage.yaml")) }},
		{name: "schema: bad approval", rule: "schema", stage: "two", sev: workflow.SeverityError, contains: "stages/two/stage.yaml",
			files: map[string]string{"stages/two/stage.yaml": stageYAML("two", "two", "") + "approval: maybe\n"}},
		{name: "schema: unknown field", rule: "schema", stage: "two", sev: workflow.SeverityError, contains: "stages/two/stage.yaml",
			files: map[string]string{"stages/two/stage.yaml": stageYAML("two", "two", "colour: red\n")}},
		{name: "id mismatch", rule: "stage-id-mismatch", stage: "two", sev: workflow.SeverityError, contains: "specification",
			files: map[string]string{"stages/two/stage.yaml": stageYAML("specification", "two", "")}},
		{name: "orphan folder", rule: "unlisted-stage", stage: "extra", sev: workflow.SeverityWarning, contains: "never runs",
			files: map[string]string{"stages/extra/stage.yaml": stageYAML("extra", "extra", "")}},
		{name: "symlinked instructions outside", rule: "path-escape", stage: "two", sev: workflow.SeverityError, contains: "instructions.md",
			setup: func(t *testing.T, dir string) {
				outside := filepath.Join(t.TempDir(), "secret.md")
				_ = os.WriteFile(outside, []byte("TOP SECRET "+lintWords), 0o644)
				p := filepath.Join(dir, "stages/two/instructions.md")
				_ = os.Remove(p)
				if err := os.Symlink(outside, p); err != nil {
					t.Skip(err)
				}
			}},
		{name: "symlinked stage folder outside", rule: "path-escape", stage: "two", sev: workflow.SeverityError, contains: "stages/two",
			setup: func(t *testing.T, dir string) {
				outside := t.TempDir()
				put(t, outside, map[string]string{"stage.yaml": stageYAML("two", "two", ""), "instructions.md": lintWords})
				_ = os.RemoveAll(filepath.Join(dir, "stages/two"))
				if err := os.Symlink(outside, filepath.Join(dir, "stages/two")); err != nil {
					t.Skip(err)
				}
			}},
		{name: "oversized instructions", rule: "file-too-large", stage: "two", sev: workflow.SeverityError, contains: "limit",
			files: map[string]string{"stages/two/instructions.md": big}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := draft(t, c.files)
			if c.setup != nil {
				c.setup(t, dir)
			}
			got := lint(t, dir)
			f := find(got, c.rule, c.stage)
			if f == nil {
				t.Fatalf("no %s for %q in %+v", c.rule, c.stage, got)
			}
			if f.Severity != c.sev || !strings.Contains(f.Message, c.contains) || strings.Contains(f.Message, "\n") {
				t.Errorf("finding %+v, want severity %s containing %q", *f, c.sev, c.contains)
			}
			if strings.Contains(f.Message, "TOP SECRET") {
				t.Error("escaped file content leaked")
			}
		})
	}
}

func TestLintLoadSymlinkInsideIsFine(t *testing.T) {
	dir := draft(t, map[string]string{"shared.md": lintWords})
	p := filepath.Join(dir, "stages/two/instructions.md")
	_ = os.Remove(p)
	if err := os.Symlink(filepath.Join(dir, "shared.md"), p); err != nil {
		t.Skip(err)
	}
	if f := find(lint(t, dir), "path-escape", "two"); f != nil {
		t.Errorf("symlink inside the folder rejected: %+v", f)
	}
}

func TestLintLoadDotFoldersIgnored(t *testing.T) {
	dir := draft(t, map[string]string{"stages/.git/HEAD": "x", "stages/.DS_Store": "x"})
	if got := lint(t, dir); len(got) != 0 {
		t.Errorf("findings %+v", got)
	}
}

func TestLintLoadReportsEveryBrokenStage(t *testing.T) {
	dir := draft(t, map[string]string{
		"workflow.yaml":                "version: 1\nid: demo\nstages: [one, two, three]\n",
		"stages/one/stage.yaml":        "version: 1\nid: [unclosed\n",
		"stages/two/stage.yaml":        stageYAML("two", "two", "colour: red\n"),
		"stages/three/stage.yaml":      stageYAML("three", "three", "") + "depends_on: [{stage: one, requires: done}]\n",
		"stages/three/instructions.md": lintWords,
	})
	got := lint(t, dir)
	for _, w := range [][2]string{{"schema", "one"}, {"schema", "two"}} {
		if find(got, w[0], w[1]) == nil {
			t.Errorf("missing %v in %+v", w, got)
		}
	}
	// Stage "one" failed to load: nothing about it is invented.
	if find(got, "unknown-dependency", "three") != nil || find(got, "unproduced-input", "three") != nil {
		t.Errorf("cascade noise: %+v", got)
	}
}

func TestLintLoadBrokenWorkflowYAML(t *testing.T) {
	dir := draft(t, map[string]string{"workflow.yaml": "version: 1\nid: [oops\n"})
	got := lint(t, dir)
	if len(got) != 1 || got[0].Rule != "schema" || got[0].Stage != "" {
		t.Errorf("got %+v", got)
	}
}

func TestLintLoadWorkflowSchemaError(t *testing.T) {
	dir := draft(t, map[string]string{"workflow.yaml": "version: 1\nid: Demo Flow\nstages: [one, two]\n"})
	if find(lint(t, dir), "schema", "") == nil {
		t.Error("schema error for the id not reported")
	}
}

func TestLintLoadNotAWorkflowDir(t *testing.T) {
	for name, dir := range map[string]string{
		"missing":     filepath.Join(t.TempDir(), "nope"),
		"empty":       t.TempDir(),
		"a file":      filepath.Join(draft(t, nil), "workflow.yaml"),
		"no workflow": filepath.Join(draft(t, nil), "stages"),
	} {
		if _, err := LintLoad(dir, ""); err == nil || !strings.Contains(err.Error(), ErrNotWorkflowDir.Error()) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestLintLoadProtocolSources(t *testing.T) {
	// Draft under a task folder: no sibling, no home: embedded names resolve.
	if got := lint(t, draft(t, nil)); find(got, "unknown-protocol", "") != nil {
		t.Errorf("embedded protocol not found: %+v", got)
	}
	unknown := map[string]string{"workflow.yaml": "version: 1\nid: demo\nstages: [one, two]\nprotocols: [house-style]\n"}
	dir := draft(t, unknown)
	if find(lint(t, dir), "unknown-protocol", "") == nil {
		t.Fatal("unknown protocol accepted")
	}
	// Sibling _protocols.
	put(t, filepath.Dir(dir), map[string]string{"_protocols/house-style.md": "Be nice."})
	if f := find(lint(t, dir), "unknown-protocol", ""); f != nil {
		t.Errorf("sibling protocol not found: %+v", f)
	}
	// Home _protocols.
	dir2 := draft(t, unknown)
	home := t.TempDir()
	put(t, home, map[string]string{"workflows/_protocols/house-style.md": "Be nice."})
	in, err := LintLoad(dir2, home)
	if err != nil {
		t.Fatal(err)
	}
	if f := find(workflow.Lint(in), "unknown-protocol", ""); f != nil {
		t.Errorf("home protocol not found: %+v", f)
	}
	// A _protocols folder inside the draft is ignored.
	dir3 := draft(t, unknown)
	put(t, dir3, map[string]string{"_protocols/house-style.md": "Be nice."})
	if find(lint(t, dir3), "unknown-protocol", "") == nil {
		t.Error("protocol inside the draft was accepted")
	}
}

func TestLintLoadExtends(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "bug-fix")
	put(t, dir, map[string]string{
		"workflow.yaml": "version: 1\nid: bug-fix\nextends: global:bug-fix\noverrides:\n  stages:\n    rca:\n      instructions: {mode: append, file: extra.md}\n",
		"extra.md":      "Also check the logs.",
	})
	got := lint(t, dir)
	if len(got) != 1 || got[0].Rule != "base-skipped" || got[0].Severity != workflow.SeverityWarning {
		t.Fatalf("got %+v", got)
	}
	put(t, dir, map[string]string{"workflow.yaml": "version: 1\nid: bug-fix\nextends: global:bug-fix\noverrides:\n  stages:\n    rca:\n      instructions: {mode: append, file: ../../secrets.md}\n  add_stages:\n    - {after: rca, dir: stages/extra}\n"})
	got = lint(t, dir)
	if find(got, "path-escape", "rca") == nil || find(got, "missing-stage", "extra") == nil || find(got, "base-skipped", "") == nil {
		t.Errorf("got %+v", got)
	}
}

func TestLintLoadWritesNothing(t *testing.T) {
	dir := draft(t, nil)
	home := filepath.Join(t.TempDir(), "no-such-home")
	before := snapshot(t, filepath.Dir(dir))
	if _, err := LintLoad(dir, home); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Error("home was created")
	}
	if after := snapshot(t, filepath.Dir(dir)); after != before {
		t.Errorf("tree changed:\n%s\n---\n%s", before, after)
	}
}

func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(root, p)
			b.WriteString(rel + " " + info.ModTime().String() + "\n")
		}
		return nil
	})
	return b.String()
}

func TestLintLoadStageListedTwice(t *testing.T) {
	dir := draft(t, map[string]string{"workflow.yaml": "version: 1\nid: demo\nstages: [one, two, two]\nprotocols: [checkpoints]\n"})
	got := lint(t, dir)
	if f := find(got, "duplicate-stage", "two"); f == nil {
		t.Fatalf("no duplicate-stage in %+v", got)
	}
	// The stage is loaded once: no knock-on duplicate skill or output.
	for _, f := range got {
		if f.Rule == "duplicate-skill" || f.Rule == "duplicate-output" {
			t.Errorf("cascade: %+v", f)
		}
	}
}

func TestLintLoadEmptyOverrideFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bug-fix")
	put(t, dir, map[string]string{
		"workflow.yaml": "version: 1\nid: bug-fix\nextends: global:bug-fix\noverrides:\n  stages:\n    rca:\n      instructions: {mode: append, file: \"\"}\n",
	})
	f := find(lint(t, dir), "schema", "rca")
	if f == nil || !strings.Contains(f.Message, "instructions.file is empty") {
		t.Errorf("finding %+v", f)
	}
}

func TestLintLoadControlCharactersInFolderName(t *testing.T) {
	dir := draft(t, nil)
	name := "x\x1b[31mRED\x1b[0m"
	if err := os.MkdirAll(filepath.Join(dir, "stages", name), 0o755); err != nil {
		t.Skip(err)
	}
	for _, f := range lint(t, dir) {
		for _, s := range []string{f.Rule, f.Stage, f.Message} {
			if strings.ContainsRune(s, 0x1b) {
				t.Errorf("escape character in %+v", f)
			}
		}
	}
}
