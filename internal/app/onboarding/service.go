// Package onboarding implements the first-run checks (journey J1, steps 1–2).
package onboarding

import (
	"context"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// ToolCheck is the result of detecting one required tool.
type ToolCheck struct {
	Name    string
	Found   bool
	Path    string
	Version string
	// Problem is a short description of what's wrong ("" when healthy).
	Problem string
	// Fix is a hint telling the user how to fix Problem.
	Fix string
}

// OK reports whether the tool is usable.
func (t ToolCheck) OK() bool { return t.Found && t.Problem == "" }

// Service runs onboarding checks.
type Service struct {
	git     ports.Git
	runtime ports.Runtime
}

// New builds a Service.
func New(git ports.Git, runtime ports.Runtime) *Service {
	return &Service{git: git, runtime: runtime}
}

// CheckTools detects git and the coding runtime.
func (s *Service) CheckTools(ctx context.Context) []ToolCheck {
	checks := make([]ToolCheck, 0, 2)

	g := ToolCheck{Name: "git"}
	if v, err := s.git.Version(ctx); err != nil {
		g.Problem = "git not found"
		g.Fix = "Install the Xcode command line tools: xcode-select --install"
	} else {
		g.Found, g.Version = true, v
	}
	checks = append(checks, g)

	r := ToolCheck{Name: s.runtime.Name()}
	info, err := s.runtime.Detect(ctx)
	switch {
	case err != nil:
		r.Problem = r.Name + " not found on PATH"
		r.Fix = "Install it, or set runtime." + r.Name + ".binary in settings.yaml"
	default:
		r.Found, r.Path, r.Version = true, info.Path, info.Version
		if !info.Supported {
			r.Problem = "version " + info.Version + " is older than the minimum " + info.MinVersion
			r.Fix = "Update " + r.Name + " to " + info.MinVersion + " or newer"
		}
	}
	checks = append(checks, r)
	return checks
}
