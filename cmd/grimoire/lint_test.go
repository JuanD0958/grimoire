package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cmdWords = "Read the inputs, do the work for this stage, write the output file, and stop at a checkpoint so the developer can confirm the result before the next stage starts running."

func stageFile(id string) string {
	return "version: 1\nid: " + id + "\nname: " + id + "\nskill: " + id + "\ndescription: d\ninputs: [ticket.md]\noutputs: [" + id + ".md]\napproval: none\n"
}

// cmdDraft writes a clean two-stage workflow and returns its folder.
func cmdDraft(t *testing.T, extra map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "wf")
	files := map[string]string{
		"workflow.yaml":              "version: 1\nid: demo\nname: Demo\nstages: [one, two]\nprotocols: [checkpoints]\n",
		"stages/one/stage.yaml":      stageFile("one"),
		"stages/one/instructions.md": cmdWords,
		"stages/two/stage.yaml":      stageFile("two"),
		"stages/two/instructions.md": cmdWords,
	}
	for k, v := range extra {
		files[k] = v
	}
	for rel, c := range files {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func lintCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(append([]string{"workflow", "lint"}, args...), strings.NewReader(""), &out, &errb)
	return code, out.String(), errb.String()
}

func TestLintCommandClean(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	code, out, errs := lintCmd(t, cmdDraft(t, nil))
	if code != 0 || out != "0 errors, 0 warnings\n" || errs != "" {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestLintCommandWarningsOnlyExitsZero(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, map[string]string{"stages/two/instructions.md": "Too short."})
	code, out, _ := lintCmd(t, dir)
	if code != 0 {
		t.Errorf("code=%d out=%q", code, out)
	}
	if !strings.Contains(out, "warning  short-instructions  two  ") || !strings.HasSuffix(out, "0 errors, 1 warnings\n") {
		t.Errorf("out=%q", out)
	}
}

func TestLintCommandErrorsExitOne(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, map[string]string{
		"workflow.yaml":              "version: 1\nid: demo\nstages: [one, two]\nprotocols: [evidnce]\n",
		"stages/two/instructions.md": "Too short.",
	})
	code, out, _ := lintCmd(t, dir)
	if code != 1 {
		t.Errorf("code=%d", code)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if lines[0] != `error  unknown-protocol  -  protocol "evidnce" not found (expected _protocols/evidnce.md)` {
		t.Errorf("first line %q", lines[0])
	}
	if lines[len(lines)-1] != "1 errors, 1 warnings" {
		t.Errorf("summary %q", lines[len(lines)-1])
	}
}

func TestLintCommandJSON(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, map[string]string{"workflow.yaml": "version: 1\nid: demo\nstages: [one, two]\nprotocols: [evidnce]\n"})
	for _, args := range [][]string{{dir, "--json"}, {"--json", dir}} {
		code, out, _ := lintCmd(t, args...)
		var got struct {
			Findings []struct{ Rule, Severity, Stage, Message string }
			Errors   int
			Warnings int
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: not JSON: %q", args, out)
		}
		if code != 1 || got.Errors != 1 || got.Warnings != 0 || len(got.Findings) != 1 || got.Findings[0].Rule != "unknown-protocol" || got.Findings[0].Stage != "" || got.Findings[0].Severity != "error" {
			t.Errorf("%v: code=%d %+v", args, code, got)
		}
	}
	code, out, _ := lintCmd(t, cmdDraft(t, nil), "--json")
	if code != 0 || strings.TrimSpace(out) != `{"findings":[],"errors":0,"warnings":0}` {
		t.Errorf("empty: code=%d out=%q", code, out)
	}
}

func TestLintCommandProtocolSources(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GRIMOIRE_HOME", home)
	files := map[string]string{"workflow.yaml": "version: 1\nid: demo\nstages: [one, two]\nprotocols: [house-style]\n"}
	dir := cmdDraft(t, files)
	if code, _, _ := lintCmd(t, dir); code != 1 {
		t.Fatalf("unknown protocol accepted (code %d)", code)
	}
	if err := os.MkdirAll(filepath.Join(home, "workflows", "_protocols"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(home, "workflows", "_protocols", "house-style.md"), []byte("Be kind."), 0o644)
	if code, out, _ := lintCmd(t, dir); code != 0 {
		t.Errorf("home protocol not found: %q", out)
	}
}

func TestLintCommandUsageErrors(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, nil)
	file := filepath.Join(dir, "workflow.yaml")
	for name, args := range map[string][]string{
		"no dir":       {},
		"missing":      {filepath.Join(t.TempDir(), "nope")},
		"a file":       {file},
		"no workflow":  {t.TempDir()},
		"extra arg":    {dir, "other"},
		"unknown flag": {dir, "--fix"},
	} {
		code, out, errs := lintCmd(t, args...)
		if code != 2 || out != "" || errs == "" {
			t.Errorf("%s: code=%d out=%q err=%q", name, code, out, errs)
		}
	}
	for _, args := range [][]string{{"workflow"}, {"workflow", "other"}} {
		var out, errb bytes.Buffer
		if code := run(args, strings.NewReader(""), &out, &errb); code != 2 || out.Len() != 0 || !strings.Contains(errb.String(), "usage: grimoire workflow lint") {
			t.Errorf("%v: code=%d out=%q err=%q", args, code, out.String(), errb.String())
		}
	}
}

func TestLintCommandHasNoSideEffects(t *testing.T) {
	home := filepath.Join(t.TempDir(), "absent")
	t.Setenv("GRIMOIRE_HOME", home)
	lintCmd(t, cmdDraft(t, nil))
	if _, err := os.Stat(home); !os.IsNotExist(err) {
		t.Errorf("GRIMOIRE_HOME was created: %v", err)
	}
}

func TestLintCommandSiblingProtocolsAndBuiltins(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	// The repo's own built-ins, in place, sibling _protocols included.
	root := filepath.Join("..", "..", "assets", "workflows")
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		n++
		code, out, _ := lintCmd(t, filepath.Join(root, e.Name()))
		if code != 0 || out != "0 errors, 0 warnings\n" {
			t.Errorf("%s: code=%d out=%q", e.Name(), code, out)
		}
	}
	if n == 0 {
		t.Fatal("no built-in workflows found")
	}
}

func TestLintCommandUnparseableWorkflowExitsOne(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, map[string]string{"workflow.yaml": "version: 1\nid: [oops\n"})
	code, out, _ := lintCmd(t, dir)
	if code != 1 || !strings.HasPrefix(out, "error  schema  -  workflow.yaml:") || !strings.HasSuffix(out, "1 errors, 0 warnings\n") {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestLintCommandSecretOnlyExitsZero(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	token := "ghp_" + strings.Repeat("a1", 20)
	dir := cmdDraft(t, map[string]string{"stages/one/instructions.md": cmdWords + " Use " + token + " to log in."})
	code, out, _ := lintCmd(t, dir)
	if code != 0 || !strings.Contains(out, "secret-like") || strings.Contains(out, token) || !strings.HasSuffix(out, "0 errors, 1 warnings\n") {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestLintCommandDoubleDashEndsFlags(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, nil)
	dashed := filepath.Join(filepath.Dir(dir), "-draft")
	if err := os.Rename(dir, dashed); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if err := os.Chdir(filepath.Dir(dashed)); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	if code, _, errs := lintCmd(t, "-draft"); code != 2 || !strings.Contains(errs, "unknown flag") {
		t.Errorf("without --: code=%d err=%q", code, errs)
	}
	if code, out, errs := lintCmd(t, "--", "-draft"); code != 0 || out != "0 errors, 0 warnings\n" {
		t.Errorf("with --: code=%d out=%q err=%q", code, out, errs)
	}
	if code, out, _ := lintCmd(t, "--json", "--", "-draft"); code != 0 || !strings.HasPrefix(out, `{"findings":[]`) {
		t.Errorf("json with --: code=%d out=%q", code, out)
	}
}

func TestLintCommandPrintsNoEscapes(t *testing.T) {
	t.Setenv("GRIMOIRE_HOME", filepath.Join(t.TempDir(), "absent"))
	dir := cmdDraft(t, nil)
	if err := os.MkdirAll(filepath.Join(dir, "stages", "x\x1b[31mRED"), 0o755); err != nil {
		t.Skip(err)
	}
	_, out, _ := lintCmd(t, dir)
	if strings.ContainsRune(out, 0x1b) || !strings.Contains(out, "unlisted-stage") {
		t.Errorf("out=%q", out)
	}
}
