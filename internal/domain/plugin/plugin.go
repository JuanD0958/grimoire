// Package plugin holds Plugin Intelligence's pure logic: the project profile
// detected from marker files, the plugin model with its inspection data,
// and rule-based matching with explained reasons (plugin-intelligence.md).
package plugin

import "fmt"

// Plugin is a catalog entry (an existing runtime plugin, never one of ours).
type Plugin struct {
	ID           string // name@marketplace
	Name         string
	Marketplace  string
	Description  string
	Category     string
	Author       string
	Version      string
	Homepage     string
	InstallCount int
	Installed    bool
	Scope        string // user | project | local, when installed
	Enabled      bool
	// LocalDir is where the plugin's files are on disk ("" = remote source,
	// files only available after install).
	LocalDir string
	// Origin describes the source (path inside the marketplace, or git URL@ref).
	Origin string
}

// Hook is a hook a plugin registers.
type Hook struct {
	Event, Matcher, Command string
}

// Server is an MCP or LSP server a plugin starts or connects to.
type Server struct {
	Name   string
	Kind   string // stdio | http | sse | lsp
	Target string // command line or URL
	Env    []string
}

// Inspection is what a plugin contains, read from its files without running
// any of its code.
type Inspection struct {
	Plugin   Plugin
	Skills   []string
	Commands []string
	Agents   []string
	Hooks    []Hook
	MCP      []Server
	LSP      []Server
	// Complete is false when the files aren't on disk (remote source).
	Complete bool
	Notes    []string
}

// Risks summarizes what the plugin can do beyond adding instructions.
func (i Inspection) Risks() []string {
	var r []string
	if n := len(i.Hooks); n > 0 {
		r = append(r, fmt.Sprintf("registers %d hook(s) that run shell commands automatically", n))
	}
	for _, s := range i.MCP {
		switch s.Kind {
		case "http", "sse":
			r = append(r, fmt.Sprintf("MCP server %q connects to %s (network)", s.Name, s.Target))
		default:
			r = append(r, fmt.Sprintf("MCP server %q runs a local program: %s", s.Name, s.Target))
		}
		if len(s.Env) > 0 {
			r = append(r, fmt.Sprintf("MCP server %q reads %v from your environment", s.Name, s.Env))
		}
	}
	for _, s := range i.LSP {
		r = append(r, fmt.Sprintf("language server %q runs %s (must be installed)", s.Name, s.Target))
	}
	if !i.Complete {
		r = append(r, "files are fetched at install time, so components can't be listed beforehand")
	}
	return r
}
