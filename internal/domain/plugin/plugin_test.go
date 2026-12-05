package plugin

import (
	"strings"
	"testing"
)

var catalog = []Plugin{
	{Name: "gopls-lsp", Description: "Go language server for code intelligence and refactoring", InstallCount: 100},
	{Name: "typescript-lsp", Description: "TypeScript/JavaScript language server"},
	{Name: "ui5-typescript-conversion", Description: "Convert SAPUI5 apps to TypeScript"},
	{Name: "terraform", Description: "The Terraform MCP Server for IaC"},
	{Name: "github", Description: "Official GitHub MCP server"},
	{Name: "atlassian", Description: "Jira and Confluence"},
	{Name: "go-to-market", Description: "Plan launches"},
	{Name: "frontend-design", Description: "Build distinctive UIs with React and Tailwind"},
	{Name: "playwright", Description: "Browser automation"},
}

func names(recs []Rec) string {
	var out []string
	for _, r := range recs {
		out = append(out, r.Plugin.Name)
	}
	return strings.Join(out, ",")
}

func TestDetectGo(t *testing.T) {
	p := Detect(RepoFacts{Paths: []string{"go.mod", "cmd/x/main.go", "internal/a.go", ".github/workflows/ci.yml", "Dockerfile"},
		Remotes: []string{"git@github.com:acme/api.git"}})
	var got []string
	for _, s := range p.Signals {
		got = append(got, s.Name)
	}
	if strings.Join(got, ",") != "Go,Docker,GitHub Actions,GitHub" {
		t.Errorf("signals %v", got)
	}
	if p.Signals[0].Evidence != "go.mod, 2 .go file(s)" {
		t.Errorf("evidence %q", p.Signals[0].Evidence)
	}
	recs := Match(p, catalog)
	if names(recs) != "github,gopls-lsp" {
		t.Errorf("recs %s", names(recs))
	}
	if !strings.Contains(strings.Join(recs[1].Reasons, " "), "Repo uses Go (go.mod") {
		t.Errorf("reasons %v", recs[1].Reasons)
	}
}

func TestDetectTSReact(t *testing.T) {
	p := Detect(RepoFacts{Paths: []string{"package.json", "tsconfig.json", "src/App.tsx"},
		Files: map[string]string{"package.json": `{"dependencies":{"react":"^18"},"devDependencies":{"@playwright/test":"1"}}`}})
	if p.Has("JavaScript") || !p.Has("TypeScript") || !p.Has("React") || !p.Has("Playwright") {
		t.Fatalf("%+v", p.Signals)
	}
	got := names(Match(p, catalog))
	if got != "playwright,typescript-lsp" {
		t.Errorf("recs %s (ui5 must stay below the threshold)", got)
	}
}

func TestDetectTerraformAndIntegrations(t *testing.T) {
	p := Detect(RepoFacts{Paths: []string{"main.tf", "modules/vpc/main.tf"}}).WithIntegrations([]string{"jira"})
	if got := names(Match(p, catalog)); got != "atlassian,terraform" {
		t.Errorf("recs %s", got)
	}
	// A package.json alone (tooling) isn't a JavaScript project.
	if Detect(RepoFacts{Paths: []string{"package.json"}}).Has("JavaScript") {
		t.Error("package.json alone detected as JavaScript")
	}
}

func TestInstalledExcludedAndOverlap(t *testing.T) {
	p := Detect(RepoFacts{Paths: []string{"go.mod", "a.go"}})
	cat := append([]Plugin{{Name: "go-tools-lsp", Description: "golang helpers", Installed: true}}, catalog...)
	recs := Match(p, cat)
	if len(recs) != 0 {
		t.Errorf("gopls should drop below the threshold when Go is covered: %+v", recs)
	}
}

func TestRisks(t *testing.T) {
	i := Inspection{Complete: true, Hooks: []Hook{{Event: "PreToolUse", Command: "x.sh"}},
		MCP: []Server{{Name: "github", Kind: "http", Target: "https://api.example/mcp", Env: []string{"GITHUB_PERSONAL_ACCESS_TOKEN"}}},
		LSP: []Server{{Name: "gopls", Kind: "lsp", Target: "gopls"}}}
	r := strings.Join(i.Risks(), "\n")
	for _, want := range []string{"1 hook(s)", "connects to https://api.example/mcp", "GITHUB_PERSONAL_ACCESS_TOKEN", `"gopls" runs gopls`} {
		if !strings.Contains(r, want) {
			t.Errorf("missing %q in\n%s", want, r)
		}
	}
	if !strings.Contains(strings.Join(Inspection{}.Risks(), " "), "fetched at install time") {
		t.Error("incomplete inspection not flagged")
	}
}
