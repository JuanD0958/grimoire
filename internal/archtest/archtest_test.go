// Package archtest enforces the layer rules from docs/architecture/overview.md.
package archtest

import (
	"bufio"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const module = "github.com/JuanD0958/grimoire"

func repoRoot(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// packages returns import path → non-test imports for every package in the module.
func packages(t *testing.T) map[string][]string {
	t.Helper()
	cmd := exec.Command("go", "list", "-f", "{{.ImportPath}}|{{join .Imports \",\"}}", "./...")
	cmd.Dir = repoRoot(t)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	pkgs := map[string][]string{}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	for sc.Scan() {
		path, imports, _ := strings.Cut(sc.Text(), "|")
		if imports == "" {
			pkgs[path] = nil
		} else {
			pkgs[path] = strings.Split(imports, ",")
		}
	}
	return pkgs
}

func layer(pkg string) string {
	rel := strings.TrimPrefix(pkg, module+"/")
	for _, l := range []string{"internal/domain", "internal/app", "internal/ports", "internal/tui", "internal/adapters"} {
		if rel == l || strings.HasPrefix(rel, l+"/") {
			return strings.TrimPrefix(l, "internal/")
		}
	}
	return ""
}

func internal(imp string) bool { return strings.HasPrefix(imp, module+"/") }

// thirdParty reports whether imp is outside the standard library and this module.
func thirdParty(imp string) bool {
	if internal(imp) {
		return false
	}
	first, _, _ := strings.Cut(imp, "/")
	return strings.Contains(first, ".")
}

// I/O-capable standard packages the pure domain must not use.
var domainForbiddenStd = map[string]bool{
	"os": true, "os/exec": true, "os/signal": true, "io/ioutil": true, "syscall": true,
	"net": true, "net/http": true, "database/sql": true, "log": true, "log/slog": true,
}

func TestLayerRules(t *testing.T) {
	for pkg, imports := range packages(t) {
		l := layer(pkg)
		for _, imp := range imports {
			il := layer(imp)
			switch l {
			case "domain":
				if internal(imp) && il != "domain" {
					t.Errorf("rule 1: domain package %s imports %s", pkg, imp)
				}
				if thirdParty(imp) || domainForbiddenStd[imp] {
					t.Errorf("rule 1: domain package %s imports I/O or third-party package %s", pkg, imp)
				}
			case "ports":
				if internal(imp) && il != "domain" {
					t.Errorf("ports imports %s (only domain allowed)", imp)
				}
			case "app":
				if internal(imp) && il != "domain" && il != "ports" && il != "app" {
					t.Errorf("rule 2: app package %s imports %s", pkg, imp)
				}
			case "tui":
				if il == "adapters" {
					t.Errorf("rule 3: tui package %s imports adapter %s", pkg, imp)
				}
			case "adapters":
				if il == "tui" || il == "app" {
					t.Errorf("rule 4: adapter %s imports %s", pkg, imp)
				}
			}
		}
	}
}

// Rule 6: nothing outside adapters/claude (and the composition root that
// wires it) mentions Claude.
func TestOnlyClaudeAdapterMentionsClaude(t *testing.T) {
	root := repoRoot(t)
	re := regexp.MustCompile(`(?i)claude`)
	allowed := []string{
		filepath.Join("internal", "adapters", "claude"),
		filepath.Join("cmd", "grimoire"),
		filepath.Join("internal", "archtest"),
	}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		if d.IsDir() {
			if rel == "spikes" || rel == "docs" || strings.HasPrefix(d.Name(), ".") && rel != "." || rel == "~" {
				return filepath.SkipDir
			}
			for _, a := range allowed {
				if rel == a {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if loc := re.FindIndex(data); loc != nil {
			line := strings.Count(string(data[:loc[0]]), "\n") + 1
			t.Errorf("rule 6: %s:%d mentions Claude outside internal/adapters/claude", rel, line)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The protected workflows are embedded assets, not Go code, so rule 6 above
// doesn't scan them. Their text must stay runtime-neutral too (ADR-0016): the
// runtime-specific wording belongs to the adapter.
func TestProtectedAssetsAreRuntimeNeutral(t *testing.T) {
	root := filepath.Join(repoRoot(t), "assets", "protected")
	re := regexp.MustCompile(`(?i)claude`)
	files := 0
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		files++
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if loc := re.FindIndex(data); loc != nil {
			rel, _ := filepath.Rel(repoRoot(t), p)
			t.Errorf("%s:%d mentions the runtime vendor", rel, strings.Count(string(data[:loc[0]]), "\n")+1)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files == 0 {
		t.Fatal("no protected assets found")
	}
}
