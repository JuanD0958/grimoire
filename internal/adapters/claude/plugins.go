package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/plugin"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// OfficialMarketplace is the curated marketplace Grimoire recommends from
// (user decision, M7: official only).
const OfficialMarketplace = "claude-plugins-official"

var _ ports.PluginManager = (*Runtime)(nil)

// cli runs `claude <args>` in dir with the scrubbed environment used for
// sessions and returns stdout (stderr is folded into the error).
func (r *Runtime) cli(ctx context.Context, dir string, timeout time.Duration, args ...string) ([]byte, []byte, error) {
	bin, err := exec.LookPath(r.Binary)
	if err != nil {
		return nil, nil, fmt.Errorf("%s not found: %w", r.Binary, err)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !dropped(kv) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

type marketplaceInfo struct {
	Name            string `json:"name"`
	InstallLocation string `json:"installLocation"`
}

type marketEntry struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Category    string          `json:"category"`
	Version     string          `json:"version"`
	Homepage    string          `json:"homepage"`
	Source      json.RawMessage `json:"source"`
	Author      struct {
		Name string `json:"name"`
	} `json:"author"`
	LSPServers map[string]lspDecl `json:"lspServers"`
	MCPServers map[string]mcpDecl `json:"mcpServers"`
	Hooks      json.RawMessage    `json:"hooks"`
}

type lspDecl struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

type mcpDecl struct {
	Type    string            `json:"type"`
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	URL     string            `json:"url"`
	Env     map[string]string `json:"env"`
	Headers map[string]string `json:"headers"`
}

// official returns the official marketplace's location and entries.
func (r *Runtime) official(ctx context.Context, repo string) (string, []marketEntry, error) {
	out, stderr, err := r.cli(ctx, repo, 30*time.Second, "plugin", "marketplace", "list", "--json")
	if err != nil {
		return "", nil, fmt.Errorf("list marketplaces: %w: %s", err, firstLine(stderr))
	}
	var ms []marketplaceInfo
	if err := json.Unmarshal(out, &ms); err != nil {
		return "", nil, fmt.Errorf("list marketplaces: %w", err)
	}
	for _, m := range ms {
		if m.Name != OfficialMarketplace || m.InstallLocation == "" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(m.InstallLocation, ".claude-plugin", "marketplace.json"))
		if err != nil {
			return "", nil, err
		}
		var mk struct {
			Plugins []marketEntry `json:"plugins"`
		}
		if err := json.Unmarshal(b, &mk); err != nil {
			return "", nil, fmt.Errorf("marketplace.json: %w", err)
		}
		return m.InstallLocation, mk.Plugins, nil
	}
	return "", nil, fmt.Errorf("the %s marketplace isn't added (run: %s plugin marketplace add anthropics/claude-plugins-official)", OfficialMarketplace, r.Binary)
}

// sourceDir resolves an entry's files on disk ("" for remote sources).
func sourceDir(location string, e marketEntry) (dir, origin string) {
	var s string
	if json.Unmarshal(e.Source, &s) == nil {
		d, err := fsstore.SafeJoin(location, strings.TrimPrefix(s, "./"))
		if err != nil {
			return "", s
		}
		return d, OfficialMarketplace + ": " + s
	}
	var obj struct {
		Source, URL, Repo, Path, Ref, Sha string
	}
	if json.Unmarshal(e.Source, &obj) == nil {
		o := obj.URL
		if o == "" {
			o = obj.Repo
		}
		if obj.Path != "" {
			o += " (" + obj.Path + ")"
		}
		if obj.Ref != "" {
			o += " @" + obj.Ref
		} else if obj.Sha != "" {
			o += " @" + obj.Sha[:min(len(obj.Sha), 12)]
		}
		return "", o
	}
	return "", string(e.Source)
}

type installedJSON struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Scope   string `json:"scope"`
	Enabled bool   `json:"enabled"`
	Project string `json:"projectPath"`
}

// Catalog implements ports.PluginManager.
func (r *Runtime) Catalog(ctx context.Context, repo string) ([]plugin.Plugin, error) {
	loc, entries, err := r.official(ctx, repo)
	if err != nil {
		return nil, err
	}
	installed := map[string]installedJSON{}
	if out, _, err := r.cli(ctx, repo, 30*time.Second, "plugin", "list", "--json"); err == nil {
		var list []installedJSON
		if json.Unmarshal(out, &list) == nil {
			for _, p := range list {
				// local/project installs only count for this repo.
				if p.Scope != ports.ScopeUser && p.Project != "" && !samePath(p.Project, repo) {
					continue
				}
				installed[p.ID] = p
			}
		}
	}
	counts := r.installCounts(ctx, repo)
	var out []plugin.Plugin
	for _, e := range entries {
		id := e.Name + "@" + OfficialMarketplace
		dir, origin := sourceDir(loc, e)
		p := plugin.Plugin{ID: id, Name: e.Name, Marketplace: OfficialMarketplace, Description: e.Description,
			Category: e.Category, Author: e.Author.Name, Version: e.Version, Homepage: e.Homepage,
			InstallCount: counts[id], LocalDir: dir, Origin: origin}
		if in, ok := installed[id]; ok {
			p.Installed, p.Scope, p.Enabled = true, in.Scope, in.Enabled
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}

// installCounts is best effort (popularity only breaks ties).
func (r *Runtime) installCounts(ctx context.Context, repo string) map[string]int {
	counts := map[string]int{}
	out, _, err := r.cli(ctx, repo, 45*time.Second, "plugin", "list", "--available", "--json")
	if err != nil {
		return counts
	}
	var res struct {
		Available []struct {
			PluginID     string `json:"pluginId"`
			InstallCount int    `json:"installCount"`
		} `json:"available"`
	}
	if json.Unmarshal(out, &res) == nil {
		for _, a := range res.Available {
			counts[a.PluginID] = a.InstallCount
		}
	}
	return counts
}

// Inspect implements ports.PluginManager. It only reads JSON/Markdown files.
func (r *Runtime) Inspect(ctx context.Context, repo, id string) (plugin.Inspection, error) {
	name, market, _ := strings.Cut(id, "@")
	if market != OfficialMarketplace {
		return plugin.Inspection{}, fmt.Errorf("only %s plugins can be inspected", OfficialMarketplace)
	}
	cat, err := r.Catalog(ctx, repo)
	if err != nil {
		return plugin.Inspection{}, err
	}
	_, entries, err := r.official(ctx, repo)
	if err != nil {
		return plugin.Inspection{}, err
	}
	var in plugin.Inspection
	for _, p := range cat {
		if p.ID == id {
			in.Plugin = p
		}
	}
	if in.Plugin.ID == "" {
		return in, fmt.Errorf("plugin %s not in the catalog", id)
	}
	var entry marketEntry
	for _, e := range entries {
		if e.Name == name {
			entry = e
		}
	}
	// Components declared inline in marketplace.json.
	for n, l := range entry.LSPServers {
		in.LSP = append(in.LSP, plugin.Server{Name: n, Kind: "lsp", Target: strings.TrimSpace(l.Command + " " + strings.Join(l.Args, " "))})
	}
	for n, m := range entry.MCPServers {
		in.MCP = append(in.MCP, mcpServer(n, m))
	}
	in.Hooks = append(in.Hooks, parseHooks(entry.Hooks)...)
	dir := in.Plugin.LocalDir
	if dir == "" {
		in.Notes = append(in.Notes, "Remote source: "+in.Plugin.Origin)
		return finish(in), nil
	}
	if _, err := os.Stat(dir); err != nil {
		in.Notes = append(in.Notes, "Files not found on disk; update the marketplace and retry")
		return finish(in), nil
	}
	in.Complete = true
	manifest := struct {
		Hooks      json.RawMessage    `json:"hooks"`
		MCPServers json.RawMessage    `json:"mcpServers"`
		LSPServers map[string]lspDecl `json:"lspServers"`
	}{}
	if b, err := os.ReadFile(filepath.Join(dir, ".claude-plugin", "plugin.json")); err == nil {
		_ = json.Unmarshal(b, &manifest)
	}
	in.Hooks = append(in.Hooks, parseHooks(manifest.Hooks)...)
	if b, err := os.ReadFile(filepath.Join(dir, "hooks", "hooks.json")); err == nil {
		in.Hooks = append(in.Hooks, parseHooks(b)...)
	}
	in.MCP = append(in.MCP, parseMCP(manifest.MCPServers)...)
	if b, err := os.ReadFile(filepath.Join(dir, ".mcp.json")); err == nil {
		in.MCP = append(in.MCP, parseMCP(b)...)
	}
	for n, l := range manifest.LSPServers {
		in.LSP = append(in.LSP, plugin.Server{Name: n, Kind: "lsp", Target: strings.TrimSpace(l.Command + " " + strings.Join(l.Args, " "))})
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".lsp.json")); err == nil {
		var m map[string]lspDecl
		if json.Unmarshal(b, &m) == nil {
			for n, l := range m {
				in.LSP = append(in.LSP, plugin.Server{Name: n, Kind: "lsp", Target: strings.TrimSpace(l.Command + " " + strings.Join(l.Args, " "))})
			}
		}
	}
	in.Skills = names(filepath.Join(dir, "skills"), true)
	in.Commands = names(filepath.Join(dir, "commands"), false)
	in.Agents = names(filepath.Join(dir, "agents"), false)
	return finish(in), nil
}

// finish sorts and dedupes components: a plugin may declare the same server
// or hook in marketplace.json and in its own files.
func finish(in plugin.Inspection) plugin.Inspection {
	in.MCP, in.LSP = dedupeServers(in.MCP), dedupeServers(in.LSP)
	seen := map[plugin.Hook]bool{}
	hooks := in.Hooks[:0]
	for _, h := range in.Hooks {
		if !seen[h] {
			seen[h] = true
			hooks = append(hooks, h)
		}
	}
	in.Hooks = hooks
	return in
}

func dedupeServers(ss []plugin.Server) []plugin.Server {
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].Name < ss[j].Name })
	out := ss[:0]
	for i, s := range ss {
		if i > 0 && s.Name == out[len(out)-1].Name {
			continue
		}
		out = append(out, s)
	}
	return out
}

func mcpServer(name string, m mcpDecl) plugin.Server {
	s := plugin.Server{Name: name, Kind: m.Type}
	if s.Kind == "" {
		s.Kind = "stdio"
		if m.URL != "" {
			s.Kind = "http"
		}
	}
	if m.URL != "" {
		s.Target = m.URL
	} else {
		s.Target = strings.TrimSpace(m.Command + " " + strings.Join(m.Args, " "))
	}
	seen := map[string]bool{}
	for k := range m.Env {
		seen[k] = true
	}
	for _, v := range m.Headers { // e.g. "Bearer ${GITHUB_PERSONAL_ACCESS_TOKEN}"
		for _, ref := range envRefs(v) {
			seen[ref] = true
		}
	}
	for k := range seen {
		s.Env = append(s.Env, k)
	}
	sort.Strings(s.Env)
	return s
}

// envRefs extracts ${VAR} references.
func envRefs(s string) []string {
	var out []string
	for {
		i := strings.Index(s, "${")
		if i < 0 {
			return out
		}
		j := strings.Index(s[i:], "}")
		if j < 0 {
			return out
		}
		name, _, _ := strings.Cut(s[i+2:i+j], ":")
		out = append(out, name)
		s = s[i+j:]
	}
}

// parseMCP accepts {"name": {...}} or {"mcpServers": {...}}.
func parseMCP(b []byte) []plugin.Server {
	if len(b) == 0 {
		return nil
	}
	var wrapped struct {
		MCPServers map[string]mcpDecl `json:"mcpServers"`
	}
	if json.Unmarshal(b, &wrapped) == nil && len(wrapped.MCPServers) > 0 {
		var out []plugin.Server
		for n, m := range wrapped.MCPServers {
			out = append(out, mcpServer(n, m))
		}
		return out
	}
	var flat map[string]mcpDecl
	if json.Unmarshal(b, &flat) != nil {
		return nil
	}
	var out []plugin.Server
	for n, m := range flat {
		out = append(out, mcpServer(n, m))
	}
	return out
}

// parseHooks accepts {"hooks": {Event: [...]}} or {Event: [...]}.
func parseHooks(b []byte) []plugin.Hook {
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return nil
	}
	type entry struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"hooks"`
	}
	var wrapped struct {
		Hooks map[string][]entry `json:"hooks"`
	}
	events := map[string][]entry{}
	if json.Unmarshal(b, &wrapped) == nil && len(wrapped.Hooks) > 0 {
		events = wrapped.Hooks
	} else if json.Unmarshal(b, &events) != nil {
		return nil
	}
	var out []plugin.Hook
	for ev, es := range events {
		for _, e := range es {
			for _, h := range e.Hooks {
				cmd := h.Command
				if cmd == "" {
					cmd = "(" + h.Type + ")"
				}
				out = append(out, plugin.Hook{Event: ev, Matcher: e.Matcher, Command: cmd})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Event+out[i].Command < out[j].Event+out[j].Command })
	return out
}

// names lists component names: skill folders (with SKILL.md) or *.md files.
func names(dir string, skills bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		switch {
		case skills && e.IsDir():
			if _, err := os.Stat(filepath.Join(dir, e.Name(), "SKILL.md")); err == nil {
				out = append(out, e.Name())
			}
		case !skills && !e.IsDir() && strings.HasSuffix(e.Name(), ".md"):
			out = append(out, strings.TrimSuffix(e.Name(), ".md"))
		}
	}
	return out
}

// ScopeFile implements ports.PluginManager.
func (r *Runtime) ScopeFile(repo, scope string) string {
	switch scope {
	case ports.ScopeProject:
		return filepath.Join(repo, ".claude", "settings.json")
	case ports.ScopeUser:
		if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" && filepath.IsAbs(dir) {
			return filepath.Join(dir, "settings.json")
		}
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".claude", "settings.json")
		}
		return "~/.claude/settings.json"
	}
	return filepath.Join(repo, ".claude", "settings.local.json")
}

// InstallCommand implements ports.PluginManager.
func (r *Runtime) InstallCommand(id, scope string) []string {
	return []string{r.Binary, "plugin", "install", id, "--scope", scope}
}

// Install implements ports.PluginManager. Plugins whose install needs a
// marketplace-declared command confirmed are refused (never auto-accepted).
func (r *Runtime) Install(ctx context.Context, repo, id, scope string) (string, error) {
	switch scope {
	case ports.ScopeLocal, ports.ScopeProject, ports.ScopeUser:
	default:
		return "", fmt.Errorf("invalid scope %q", scope)
	}
	if _, market, _ := strings.Cut(id, "@"); market != OfficialMarketplace {
		return "", fmt.Errorf("only %s plugins can be installed from Grimoire", OfficialMarketplace)
	}
	args := append(slices.Clip(r.InstallCommand(id, scope)[1:]), "--json")
	out, stderr, err := r.cli(ctx, repo, 3*time.Minute, args...)
	text := strings.TrimSpace(string(out) + "\n" + string(stderr))
	var res struct {
		Success      *bool  `json:"success"`
		Error        string `json:"error"`
		ShownCommand any    `json:"shownCommand"`
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "{") && json.Unmarshal([]byte(line), &res) == nil {
			break
		}
	}
	switch {
	case res.ShownCommand != nil && err != nil:
		return text, errors.New("this plugin installs by running a marketplace command; install it from the runtime directly after reviewing it")
	case err != nil:
		msg := res.Error
		if msg == "" {
			msg = firstLine(stderr)
		}
		if msg == "" {
			msg = err.Error()
		}
		return text, fmt.Errorf("install failed: %s", msg)
	}
	return text, nil
}

func firstLine(b []byte) string {
	l, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	return l
}
