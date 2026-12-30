// Package workflow holds declarative workflows: definitions, the deterministic
// merge of repository overrides onto global workflows (with provenance),
// validation, the per-task stage state machine, and approval gates. Pure.
package workflow

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Version is the schema version of workflow.yaml and stage.yaml.
const Version = 1

// Approval says whether a stage's output must be approved.
type Approval string

// Approval values.
const (
	ApprovalNone  Approval = "none"
	ApprovalAfter Approval = "after"
)

// Requirement is what a dependency needs from the stage it depends on.
type Requirement string

// Requirements.
const (
	RequiresDone     Requirement = "done"     // done, approved or skipped
	RequiresApproved Requirement = "approved" // approved and not stale
	RequiresPresent  Requirement = "present"  // soft: anything but pending
)

// Dependency is one depends_on entry.
type Dependency struct {
	Stage    string      `yaml:"stage" json:"stage"`
	Requires Requirement `yaml:"requires" json:"requires"`
}

// Stage is one step of a workflow; it maps to exactly one skill.
type Stage struct {
	ID          string       `yaml:"id" json:"id"`
	Name        string       `yaml:"name" json:"name"`
	Skill       string       `yaml:"skill" json:"skill"`
	Description string       `yaml:"description" json:"description"`
	DependsOn   []Dependency `yaml:"depends_on" json:"depends_on"`
	Inputs      []string     `yaml:"inputs" json:"inputs"`
	Outputs     []string     `yaml:"outputs" json:"outputs"`
	Approval    Approval     `yaml:"approval" json:"approval"`
	Optional    bool         `yaml:"optional" json:"optional"`
	// Model is the model the stage runs on: its own value from stage.yaml or,
	// once the workflow is resolved, the workflow default. Empty means the
	// session's model. It is an opaque token (see modelPattern).
	Model        string `yaml:"model,omitempty" json:"model,omitempty"`
	Instructions string `yaml:"-" json:"instructions"` // instructions.md
	Template     string `yaml:"-" json:"template"`     // template.md (optional)
}

// Def is a workflow.yaml as loaded (global or local).
type Def struct {
	Version         int    `yaml:"version"`
	ID              string `yaml:"id"`
	Name            string `yaml:"name"`
	Description     string `yaml:"description"`
	WorkflowVersion string `yaml:"workflow_version"`
	// Model is the default model of the stages that declare none.
	Model                string   `yaml:"model,omitempty"`
	Stages               []string `yaml:"stages"`
	RequiresCapabilities []string `yaml:"requires_capabilities"`
	// Protocols names shared instruction files (…/workflows/_protocols/<name>.md)
	// appended to every stage's skill.
	Protocols []string   `yaml:"protocols"`
	Extends   string     `yaml:"extends,omitempty"`
	Overrides *Overrides `yaml:"overrides,omitempty"`
}

// Overrides is the overrides section of a local workflow.yaml.
type Overrides struct {
	// Model replaces the workflow default model.
	Model        *string                  `yaml:"model"`
	Stages       map[string]StageOverride `yaml:"stages"`
	AddStages    []AddStage               `yaml:"add_stages"`
	RemoveStages []string                 `yaml:"remove_stages"`
}

// StageOverride replaces fields of a base stage (nil = keep).
type StageOverride struct {
	Name         *string               `yaml:"name"`
	Description  *string               `yaml:"description"`
	Approval     *Approval             `yaml:"approval"`
	Optional     *bool                 `yaml:"optional"`
	DependsOn    *[]Dependency         `yaml:"depends_on"`
	Inputs       *[]string             `yaml:"inputs"`
	Outputs      *[]string             `yaml:"outputs"`
	Model        *string               `yaml:"model"`
	Instructions *InstructionsOverride `yaml:"instructions"`
}

// InstructionsOverride changes a stage's instructions.
type InstructionsOverride struct {
	Mode string `yaml:"mode"` // replace | append | prepend
	File string `yaml:"file"`
	Text string `yaml:"-"` // loaded from File
}

// AddStage inserts a full local stage after another stage.
type AddStage struct {
	After string `yaml:"after"`
	Dir   string `yaml:"dir"`
	Stage Stage  `yaml:"-"` // loaded from Dir
}

// Source is where a workflow or a field comes from.
type Source string

// Sources.
const (
	Global Source = "global"
	Local  Source = "local"
	// Protected is a built-in loaded from embedded assets that no override,
	// copy or home/repo folder can replace (ADR-0016).
	Protected Source = "protected"
)

// Loaded is a workflow definition plus its stages, as read from disk.
type Loaded struct {
	Def    Def
	Stages []Stage // in Def.Stages order (global or purely local workflows)
	Source Source
	Dir    string
	// ProtocolTexts are the protocol files available at this level
	// (global: ~/.grimoire/workflows/_protocols, local: the repo's).
	ProtocolTexts map[string]string
}

// Protocol is a shared instruction block included in every stage's skill.
type Protocol struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Effective is the merged, validated workflow a task runs.
type Effective struct {
	ID                   string            `json:"id"`
	Name                 string            `json:"name"`
	Description          string            `json:"description"`
	WorkflowVersion      string            `json:"workflow_version"`
	Model                string            `json:"model,omitempty"` // workflow default
	Stages               []Stage           `json:"stages"`
	RequiresCapabilities []string          `json:"requires_capabilities"`
	Protocols            []Protocol        `json:"protocols,omitempty"`
	Source               Source            `json:"-"`
	Extends              string            `json:"-"`
	Provenance           map[string]Source `json:"-"` // "<stage>" or "<stage>.<field>"
	Hash                 string            `json:"-"`
}

// Stage returns the stage with id.
func (e Effective) Stage(id string) (Stage, bool) {
	for _, s := range e.Stages {
		if s.ID == id {
			return s, true
		}
	}
	return Stage{}, false
}

// BySkill returns the stage for a skill name.
func (e Effective) BySkill(skill string) (Stage, bool) {
	for _, s := range e.Stages {
		if s.Skill == skill {
			return s, true
		}
	}
	return Stage{}, false
}

// ByOutput returns the stages that produce artifact.
func (e Effective) ByOutput(artifact string) []Stage {
	var out []Stage
	for _, s := range e.Stages {
		if slices.Contains(s.Outputs, artifact) {
			out = append(out, s)
		}
	}
	return out
}

// Fields with provenance tracking.
var trackedFields = []string{"name", "description", "approval", "optional", "depends_on", "inputs", "outputs", "model", "instructions"}

// Resolve merges local onto its base (deterministic, see workflow-engine.md):
// remove_stages, then overrides.stages, then add_stages; then validates and
// hashes. local may be nil (pure global). A local workflow without extends is
// used as is. Local→local chains are rejected.
func Resolve(base *Loaded, local *Loaded) (Effective, error) {
	var e Effective
	switch {
	case local == nil && base == nil:
		return e, errors.New("no workflow")
	case local == nil:
		src := base.Source
		if src == "" {
			src = Global
		}
		e = fromLoaded(*base, src)
	case local.Def.Extends == "":
		e = fromLoaded(*local, Local)
	default:
		if local.Def.Model != "" {
			return e, fmt.Errorf("workflow %s: model is not allowed with extends; set overrides.model instead", local.Def.ID)
		}
		if !strings.HasPrefix(local.Def.Extends, "global:") {
			return e, fmt.Errorf("workflow %s: extends %q: only global workflows can be extended", local.Def.ID, local.Def.Extends)
		}
		if base == nil {
			return e, fmt.Errorf("workflow %s: base %s not found", local.Def.ID, local.Def.Extends)
		}
		e = fromLoaded(*base, Global)
		e.Source, e.Extends = Local, local.Def.Extends
		if err := applyOverrides(&e, local.Def.Overrides); err != nil {
			return e, fmt.Errorf("workflow %s: %w", local.Def.ID, err)
		}
	}
	if err := resolveProtocols(&e, base, local); err != nil {
		return e, err
	}
	if err := Validate(e); err != nil {
		return e, err
	}
	resolveModels(&e)
	e.Hash = Hash(e)
	return e, nil
}

// resolveModels gives each stage without its own model the workflow default,
// and records where the value came from. It runs after Validate, so a bad
// default is reported once and not once per stage.
func resolveModels(e *Effective) {
	if e.Model == "" {
		return
	}
	for i := range e.Stages {
		if e.Stages[i].Model == "" {
			e.Stages[i].Model = e.Model
			e.Provenance[e.Stages[i].ID+".model"] = e.Provenance["model"]
		}
	}
}

// resolveProtocols fills e.Protocols from the defining workflow's list; a
// repo-local protocol file with the same name replaces the global text.
func resolveProtocols(e *Effective, base, local *Loaded) error {
	def := base
	if local != nil && local.Def.Extends == "" {
		def = local
	}
	if def == nil {
		return nil
	}
	for _, name := range def.Def.Protocols {
		text, src := "", Global
		if base != nil {
			text = base.ProtocolTexts[name]
		}
		if local != nil {
			if t, ok := local.ProtocolTexts[name]; ok {
				text, src = t, Local
			}
		}
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("workflow %s: protocol %q not found (expected _protocols/%s.md)", e.ID, name, name)
		}
		e.Protocols = append(e.Protocols, Protocol{Name: name, Text: text})
		e.Provenance["protocol."+name] = src
	}
	return nil
}

func fromLoaded(l Loaded, src Source) Effective {
	e := Effective{
		ID: l.Def.ID, Name: l.Def.Name, Description: l.Def.Description, WorkflowVersion: l.Def.WorkflowVersion,
		Model:                l.Def.Model,
		RequiresCapabilities: l.Def.RequiresCapabilities, Source: src, Provenance: map[string]Source{},
	}
	if l.Def.Model != "" {
		e.Provenance["model"] = src
	}
	for _, s := range l.Stages {
		e.Stages = append(e.Stages, normalize(s))
		e.Provenance[s.ID] = src
		for _, f := range trackedFields {
			e.Provenance[s.ID+"."+f] = src
		}
	}
	return e
}

func normalize(s Stage) Stage {
	if s.Approval == "" {
		s.Approval = ApprovalNone
	}
	for i := range s.DependsOn {
		if s.DependsOn[i].Requires == "" {
			s.DependsOn[i].Requires = RequiresDone
		}
	}
	return s
}

func applyOverrides(e *Effective, o *Overrides) error {
	if o == nil {
		return nil
	}
	// 1. remove_stages
	for _, id := range o.RemoveStages {
		i := e.index(id)
		if i < 0 {
			return fmt.Errorf("remove_stages: unknown stage %q", id)
		}
		e.Stages = append(e.Stages[:i], e.Stages[i+1:]...)
	}
	if o.Model != nil {
		if *o.Model == "" {
			// An empty value would silently clear the base default, and the
			// linter rejects it, so refuse it here too.
			return errors.New("overrides.model must not be empty (use a name such as haiku, sonnet or opus)")
		}
		e.Model = *o.Model
		e.Provenance["model"] = Local
	}
	// 2. overrides.stages (sorted for determinism)
	ids := make([]string, 0, len(o.Stages))
	for id := range o.Stages {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		ov := o.Stages[id]
		i := e.index(id)
		if i < 0 {
			return fmt.Errorf("overrides.stages: unknown stage %q", id)
		}
		s := &e.Stages[i]
		set := func(field string) { e.Provenance[id+"."+field] = Local }
		if ov.Name != nil {
			s.Name = *ov.Name
			set("name")
		}
		if ov.Description != nil {
			s.Description = *ov.Description
			set("description")
		}
		if ov.Approval != nil {
			s.Approval = *ov.Approval
			set("approval")
		}
		if ov.Optional != nil {
			s.Optional = *ov.Optional
			set("optional")
		}
		if ov.DependsOn != nil {
			s.DependsOn = *ov.DependsOn
			set("depends_on")
		}
		if ov.Inputs != nil {
			s.Inputs = *ov.Inputs
			set("inputs")
		}
		if ov.Outputs != nil {
			s.Outputs = *ov.Outputs
			set("outputs")
		}
		if ov.Model != nil {
			if *ov.Model == "" {
				return fmt.Errorf("overrides.stages.%s.model must not be empty (use a name such as haiku, sonnet or opus)", id)
			}
			s.Model = *ov.Model
			set("model")
		}
		if in := ov.Instructions; in != nil {
			text := strings.TrimRight(in.Text, "\n")
			switch in.Mode {
			case "replace":
				s.Instructions = text + "\n"
			case "append", "":
				s.Instructions = strings.TrimRight(s.Instructions, "\n") + "\n\n" + text + "\n"
			case "prepend":
				s.Instructions = text + "\n\n" + s.Instructions
			default:
				return fmt.Errorf("stage %s: instructions mode %q (want replace|append|prepend)", id, in.Mode)
			}
			set("instructions")
		}
		*s = normalize(*s)
	}
	// 3. add_stages in declaration order
	for _, a := range o.AddStages {
		i := e.index(a.After)
		if i < 0 {
			return fmt.Errorf("add_stages: after %q: unknown stage", a.After)
		}
		st := normalize(a.Stage)
		e.Stages = slices.Insert(e.Stages, i+1, st)
		e.Provenance[st.ID] = Local
		for _, f := range trackedFields {
			e.Provenance[st.ID+"."+f] = Local
		}
	}
	return nil
}

func (e Effective) index(id string) int {
	for i, s := range e.Stages {
		if s.ID == id {
			return i
		}
	}
	return -1
}

var (
	skillPattern    = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	idPattern       = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	artifactPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*\.md$`)
	// modelPattern is the shape of a model name: an alias such as "opus" or an
	// id such as "opus-5-5" or "opus[1m]". Only the shape is checked;
	// whether the model exists is the runtime's business.
	modelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._\[\]-]{0,63}$`)
)

// Validate checks the merged workflow: ids and skills well-formed and unique,
// output artifacts unique and safe, dependencies existing, graph acyclic.
func Validate(e Effective) error {
	var errs []error
	for _, f := range structuralFindings(e, nil) {
		errs = append(errs, errors.New(f.Message))
	}
	return errors.Join(errs...)
}

func cycle(e Effective) string {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	deps := map[string][]string{}
	for _, s := range e.Stages {
		for _, d := range s.DependsOn {
			deps[s.ID] = append(deps[s.ID], d.Stage)
		}
	}
	var path []string
	var visit func(string) string
	visit = func(id string) string {
		color[id] = grey
		path = append(path, id)
		for _, d := range deps[id] {
			switch color[d] {
			case grey:
				return strings.Join(append(path, d), " → ")
			case white:
				if c := visit(d); c != "" {
					return c
				}
			}
		}
		path = path[:len(path)-1]
		color[id] = black
		return ""
	}
	for _, s := range e.Stages {
		if color[s.ID] == white {
			if c := visit(s.ID); c != "" {
				return c
			}
		}
	}
	return ""
}

// Hash is the SHA-256 of the canonical (JSON) merged form.
func Hash(e Effective) string {
	b, _ := json.Marshal(e)
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}
