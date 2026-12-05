// Package buildinfo exposes version information set at build time via
// -ldflags "-X github.com/JuanD0958/grimoire/internal/buildinfo.Version=…".
package buildinfo

import "runtime/debug"

// Set by -ldflags.
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// String returns e.g. "v0.1.0 (abc1234, 2026-12-04)".
func String() string {
	commit := Commit
	if commit == "" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			for _, s := range bi.Settings {
				if s.Key == "vcs.revision" && len(s.Value) >= 7 {
					commit = s.Value[:7]
				}
			}
		}
	}
	out := Version
	switch {
	case commit != "" && Date != "":
		out += " (" + commit + ", " + Date + ")"
	case commit != "":
		out += " (" + commit + ")"
	}
	return out
}

// Short returns the version for the header, e.g. "v0.1".
func Short() string { return Version }
