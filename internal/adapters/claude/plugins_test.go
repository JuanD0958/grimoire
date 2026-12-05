package claude

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// fakeCLI writes a fake runtime binary serving a marketplace in a temp dir.
func fakeCLI(t *testing.T) (*Runtime, string) {
	t.Helper()
	base := t.TempDir()
	mk := filepath.Join(base, "mk")
	write := func(rel, body string) {
		p := filepath.Join(mk, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(".claude-plugin/marketplace.json", `{"name":"claude-plugins-official","plugins":[
	 {"name":"gopls-lsp","description":"Go language server","source":"./plugins/gopls-lsp","category":"development","author":{"name":"Anthropic"},
	  "lspServers":{"gopls":{"command":"gopls","extensionToLanguage":{".go":"go"}}}},
	 {"name":"github","description":"Official GitHub MCP server","source":"./external_plugins/github"},
	 {"name":"guard","description":"Hooks","source":"./plugins/guard"},
	 {"name":"remote-one","description":"Remote","source":{"source":"git-subdir","url":"https://github.com/acme/p.git","path":"p","ref":"v1.2.0"}}]}`)
	write("plugins/gopls-lsp/README.md", "x")
	write("plugins/gopls-lsp/.claude-plugin/plugin.json", `{"name":"gopls-lsp","lspServers":{"gopls":{"command":"gopls"}}}`)
	write("external_plugins/github/.claude-plugin/plugin.json", `{"name":"github"}`)
	write("external_plugins/github/.mcp.json", `{"github":{"type":"http","url":"https://api.githubcopilot.com/mcp/","headers":{"Authorization":"Bearer ${GITHUB_PERSONAL_ACCESS_TOKEN}"}}}`)
	write("plugins/guard/hooks/hooks.json", `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"${CLAUDE_PLUGIN_ROOT}/check.sh"}]}]}}`)
	write("plugins/guard/skills/review/SKILL.md", "---\nname: review\n---\n")
	write("plugins/guard/commands/scan.md", "scan")
	repo := filepath.Join(base, "repo")
	_ = os.MkdirAll(repo, 0o755)
	script := `#!/bin/sh
case "$*" in
  "plugin marketplace list --json") echo '[{"name":"claude-plugins-official","installLocation":"` + mk + `"}]' ;;
  "plugin list --json") echo '[{"id":"guard@claude-plugins-official","scope":"local","enabled":true,"projectPath":"` + repo + `"},{"id":"github@claude-plugins-official","scope":"local","enabled":true,"projectPath":"/other/repo"}]' ;;
  "plugin list --available --json") echo '{"installed":[],"available":[{"pluginId":"github@claude-plugins-official","installCount":347133}]}' ;;
  "plugin install gopls-lsp@claude-plugins-official --scope local --json") echo '{"success":true,"plugin":"gopls-lsp"}'; echo "$PWD" > "` + base + `/installed-in" ;;
  plugin\ install*) echo '{"success":false,"error":"Plugin not found"}'; exit 1 ;;
  *) echo "unexpected: $*" >&2; exit 2 ;;
esac
`
	bin := filepath.Join(base, "fake-runtime")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Runtime{Binary: bin}, repo
}

func TestPluginCatalogInspectInstall(t *testing.T) {
	ctx := context.Background()
	r, repo := fakeCLI(t)
	cat, err := r.Catalog(ctx, repo)
	if err != nil || len(cat) != 4 {
		t.Fatalf("%v %v", cat, err)
	}
	by := map[string]int{}
	for i, p := range cat {
		by[p.Name] = i
	}
	gh, guard, remote := cat[by["github"]], cat[by["guard"]], cat[by["remote-one"]]
	if gh.Installed || gh.InstallCount != 347133 {
		t.Errorf("github: installed in another repo only: %+v", gh)
	}
	if !guard.Installed || guard.Scope != "local" {
		t.Errorf("guard %+v", guard)
	}
	if remote.LocalDir != "" || remote.Origin != "https://github.com/acme/p.git (p) @v1.2.0" {
		t.Errorf("remote %+v", remote)
	}

	in, err := r.Inspect(ctx, repo, "github@claude-plugins-official")
	if err != nil || !in.Complete || len(in.MCP) != 1 || in.MCP[0].Kind != "http" || strings.Join(in.MCP[0].Env, ",") != "GITHUB_PERSONAL_ACCESS_TOKEN" {
		t.Errorf("github inspection %+v %v", in, err)
	}
	in, _ = r.Inspect(ctx, repo, "guard@claude-plugins-official")
	if len(in.Hooks) != 1 || in.Hooks[0].Event != "PreToolUse" || !strings.Contains(in.Hooks[0].Command, "check.sh") ||
		strings.Join(in.Skills, ",") != "review" || strings.Join(in.Commands, ",") != "scan" {
		t.Errorf("guard inspection %+v", in)
	}
	in, _ = r.Inspect(ctx, repo, "gopls-lsp@claude-plugins-official")
	if len(in.LSP) != 1 || in.LSP[0].Target != "gopls" {
		t.Errorf("gopls inspection %+v", in)
	}
	in, _ = r.Inspect(ctx, repo, "remote-one@claude-plugins-official")
	if in.Complete || !strings.Contains(strings.Join(in.Risks(), " "), "fetched at install time") {
		t.Errorf("remote inspection %+v", in)
	}
	if _, err := r.Inspect(ctx, repo, "x@other"); err == nil {
		t.Error("non-official plugin inspected")
	}

	if got := strings.Join(r.InstallCommand("gopls-lsp@claude-plugins-official", ports.ScopeLocal)[1:], " "); got != "plugin install gopls-lsp@claude-plugins-official --scope local" {
		t.Errorf("command %q", got)
	}
	if _, err := r.Install(ctx, repo, "gopls-lsp@claude-plugins-official", ports.ScopeLocal); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(filepath.Dir(repo), "installed-in")); strings.TrimSpace(string(b)) != repo {
		if real, _ := filepath.EvalSymlinks(repo); strings.TrimSpace(string(b)) != real {
			t.Errorf("installed in %q, want repo", b)
		}
	}
	if _, err := r.Install(ctx, repo, "nope@claude-plugins-official", ports.ScopeLocal); err == nil || !strings.Contains(err.Error(), "Plugin not found") {
		t.Errorf("failed install: %v", err)
	}
	if _, err := r.Install(ctx, repo, "gopls-lsp@claude-plugins-official", "global"); err == nil {
		t.Error("bad scope accepted")
	}
}
