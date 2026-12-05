package environment

// ProjectVersion is the current schema version of <repo>/.grimoire/project.yaml.
const ProjectVersion = 1

// ProjectConfig is <repo>/.grimoire/project.yaml.
type ProjectConfig struct {
	Version         int    `yaml:"version"`
	ID              string `yaml:"id"`
	Name            string `yaml:"name"`
	DefaultBranch   string `yaml:"default_branch"`
	DefaultWorkflow string `yaml:"default_workflow"`
	// WorkflowsByType maps ticket kinds (bug, feature, investigation,
	// default) to workflow ids; missing kinds use the built-in defaults.
	WorkflowsByType map[string]string `yaml:"workflows_by_type,omitempty"`
	Tickets         TicketsConfig     `yaml:"tickets"`
	Worktrees       WorktreesConfig   `yaml:"worktrees"`
	Setup           []string          `yaml:"setup"`
	ResearchSources []string          `yaml:"research_sources"`
}

// TicketsConfig binds tracker projects to this environment.
type TicketsConfig struct {
	Source   string   `yaml:"source"`
	Projects []string `yaml:"projects"`
	JQLExtra string   `yaml:"jql_extra,omitempty"`
}

// WorktreesConfig controls branch naming and the base ref for task worktrees.
type WorktreesConfig struct {
	BranchPrefix BranchPrefix `yaml:"branch_prefix"`
	Base         string       `yaml:"base"`
	// Copy lists untracked files (relative to the repo root) copied into a new
	// worktree once, e.g. [.env]. Empty by default (Q-06).
	Copy []string `yaml:"copy"`
}

// BranchPrefix maps ticket types to branch prefixes.
type BranchPrefix struct {
	Feature string `yaml:"feature"`
	Bug     string `yaml:"bug"`
	Default string `yaml:"default"`
}

// DefaultProject returns the project.yaml written at registration.
func DefaultProject(id, name, defaultBranch string) ProjectConfig {
	if defaultBranch == "" {
		defaultBranch = "main"
	}
	return ProjectConfig{
		Version:         ProjectVersion,
		ID:              id,
		Name:            name,
		DefaultBranch:   defaultBranch,
		DefaultWorkflow: "software-development",
		Tickets:         TicketsConfig{Projects: []string{}},
		Worktrees: WorktreesConfig{
			BranchPrefix: BranchPrefix{Feature: "feat/", Bug: "fix/", Default: "task/"},
			Base:         "origin/" + defaultBranch,
			Copy:         []string{},
		},
		Setup:           []string{},
		ResearchSources: []string{},
	}
}

// PrefixFor returns the branch prefix for a ticket kind: "feature", "bug",
// or anything else (default). Falls back to "task/" (Q-15).
func (b BranchPrefix) PrefixFor(kind string) string {
	var p string
	switch kind {
	case "feature":
		p = b.Feature
	case "bug":
		p = b.Bug
	}
	if p == "" {
		p = b.Default
	}
	if p == "" {
		p = "task/"
	}
	return p
}

// Built-in workflow ids per ticket kind (dual-track: bugs → RCA, features →
// spec-driven, spikes → investigation).
var defaultWorkflowsByType = map[string]string{
	"bug":           "bug-fix",
	"investigation": "technical-investigation",
}

// WorkflowFor returns the workflow id for a ticket kind ("bug", "feature",
// "investigation", "default").
func (p ProjectConfig) WorkflowFor(kind string) string {
	if id := p.WorkflowsByType[kind]; id != "" {
		return id
	}
	if id := defaultWorkflowsByType[kind]; id != "" {
		return id
	}
	if p.DefaultWorkflow != "" {
		return p.DefaultWorkflow
	}
	return "software-development"
}
