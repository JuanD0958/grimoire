// Package config holds Grimoire's global settings (settings.yaml). Pure.
package config

import (
	"errors"
	"fmt"
	"time"
)

// SettingsVersion is the current schema version of settings.yaml.
const SettingsVersion = 1

// Settings is ~/.grimoire/config/settings.yaml.
type Settings struct {
	Version  int             `yaml:"version"`
	UI       UISettings      `yaml:"ui"`
	Sessions SessionSettings `yaml:"sessions"`
	Runtime  RuntimeSettings `yaml:"runtime"`
}

// UISettings configures the TUI.
type UISettings struct {
	Theme     string `yaml:"theme"`
	PrefixKey string `yaml:"prefix_key"`
	FPS       int    `yaml:"fps"`
	// Mouse passes wheel scrolling to sessions (terminal text selection then
	// needs Option/Shift-drag while a session captures the mouse).
	Mouse bool `yaml:"mouse"`
}

// SessionSettings configures session hosting.
type SessionSettings struct {
	WorktreeRoot     string   `yaml:"worktree_root"`
	TerminateTimeout Duration `yaml:"terminate_timeout"`
	ScrollbackLines  int      `yaml:"scrollback_lines"`
}

// RuntimeSettings selects and configures coding runtimes. Runtime-specific
// blocks are kept opaque here; adapters interpret them.
type RuntimeSettings struct {
	Default  string                    `yaml:"default"`
	Runtimes map[string]map[string]any `yaml:",inline"`
}

// Duration is a time.Duration that (un)marshals as a string like "5s".
type Duration struct{ time.Duration }

// MarshalYAML implements yaml.Marshaler without importing yaml.
func (d Duration) MarshalYAML() (any, error) { return d.String(), nil }

// UnmarshalYAML implements yaml.Unmarshaler via the generic callback form.
func (d *Duration) UnmarshalYAML(unmarshal func(any) error) error {
	var s string
	if err := unmarshal(&s); err != nil {
		return err
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	d.Duration = v
	return nil
}

// Defaults returns the settings written on first run. The runtime name and its
// default block come from the runtime adapter (the domain doesn't know runtimes).
func Defaults(runtimeName string, runtimeBlock map[string]any) Settings {
	s := Settings{
		Version: SettingsVersion,
		UI:      UISettings{Theme: "dark", PrefixKey: "ctrl+]", FPS: 30, Mouse: true},
		Sessions: SessionSettings{
			WorktreeRoot:     "~/.grimoire/worktrees",
			TerminateTimeout: Duration{5 * time.Second},
			ScrollbackLines:  5000,
		},
		Runtime: RuntimeSettings{Default: runtimeName},
	}
	if runtimeName != "" && runtimeBlock != nil {
		s.Runtime.Runtimes = map[string]map[string]any{runtimeName: runtimeBlock}
	}
	return s
}

// Validate checks semantic rules the JSON Schema can't express.
func (s Settings) Validate() error {
	var errs []error
	if s.UI.PrefixKey == "" {
		errs = append(errs, errors.New("ui.prefix_key must not be empty"))
	}
	if s.UI.FPS < 1 || s.UI.FPS > 120 {
		errs = append(errs, fmt.Errorf("ui.fps must be 1..120, got %d", s.UI.FPS))
	}
	if s.Sessions.WorktreeRoot == "" {
		errs = append(errs, errors.New("sessions.worktree_root must not be empty"))
	}
	return errors.Join(errs...)
}
