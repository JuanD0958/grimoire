// Package claude is the only package that knows about Claude Code. It
// implements ports.Runtime. M1: detection only; launch/resume/hooks in M2.
package claude

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// Name is the runtime name used in settings.yaml.
const Name = "claude"

// MinVersion is the oldest Claude Code version verified in M0 (M0-report).
const MinVersion = "2.1.326"

// Runtime is the Claude Code runtime adapter.
type Runtime struct {
	Binary string // "claude" or an absolute path (settings runtime.claude.binary)
	// PluginRoot is where per-environment skills plugins are generated
	// (~/.grimoire/runtime/claude). Empty disables skills.
	PluginRoot string
	// GrimoireVersion stamps the generated plugin's version.
	GrimoireVersion string
}

var _ ports.Runtime = (*Runtime)(nil)

// New returns a Runtime using binary (empty → "claude" from PATH).
func New(binary string) *Runtime {
	if binary == "" {
		binary = Name
	}
	return &Runtime{Binary: binary}
}

// DefaultSettings is the runtime block written to settings.yaml on first run.
func DefaultSettings() map[string]any {
	return map[string]any{"binary": Name, "extra_args": []string{}}
}

// BinaryFromSettings extracts runtime.claude.binary from the opaque block.
func BinaryFromSettings(block map[string]any) string {
	if b, ok := block["binary"].(string); ok {
		return b
	}
	return ""
}

// Name implements ports.Runtime.
func (r *Runtime) Name() string { return Name }

// Detect finds the binary and its version (`claude --version` → "2.1.326 (Claude Code)").
func (r *Runtime) Detect(ctx context.Context) (ports.RuntimeInfo, error) {
	info := ports.RuntimeInfo{Name: Name, MinVersion: MinVersion}
	path, err := exec.LookPath(r.Binary)
	if err != nil {
		return info, err
	}
	info.Path = path
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return info, fmt.Errorf("%s --version: %w", path, err)
	}
	info.Version = ParseVersion(string(out))
	info.Supported = CompareVersions(info.Version, MinVersion) >= 0
	return info, nil
}

// ParseVersion extracts the first token of `claude --version` output.
func ParseVersion(out string) string {
	f := strings.Fields(out)
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// CompareVersions compares dotted numeric versions; non-numeric parts count as 0.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(strings.TrimLeft(pa[i], "v"))
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(strings.TrimLeft(pb[i], "v"))
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}
