package reposcan

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/plugin"
)

func TestScan(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module x\n")
	write("main.go", "package main\n")
	write("web/package.json", `{"dependencies":{"react":"18"}}`)
	write("web/src/App.tsx", "")
	write("web/tsconfig.json", "{}")
	write("node_modules/react/index.js", "")
	write("infra/main.tf", "")
	write(".git/config", "[remote \"origin\"]\n\turl = git@github.com:acme/api.git\n")
	f, err := Scanner{}.Scan(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range f.Paths {
		if filepath.Dir(p) == "node_modules/react" || p == ".git/config" {
			t.Errorf("walked into %s", p)
		}
	}
	if _, ok := f.Files["web/package.json"]; !ok || len(f.Remotes) != 1 {
		t.Fatalf("facts %+v", f)
	}
	p := plugin.Detect(f)
	for _, want := range []string{"Go", "TypeScript", "React", "Terraform", "GitHub"} {
		if !p.Has(want) {
			t.Errorf("missing %s in %+v", want, p.Signals)
		}
	}
}
