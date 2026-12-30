package workflow

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Workflow-wide artifacts every stage may read.
var ticketArtifacts = []string{"ticket.md", "evidence.md"}

// minInstructionWords is the length under which instructions look unfinished.
const minInstructionWords = 30

// LintInput is what the loader could read from a workflow folder.
type LintInput struct {
	// Loaded is the workflow as read. Stages that could not be loaded are
	// absent from Loaded.Stages and named in Failed.
	Loaded Loaded
	// Failed lists stage ids that are listed but could not be loaded.
	Failed []string
	// Protocols is the set of available protocol names.
	Protocols map[string]bool
	// Prior holds findings only the loader can see (schema, paths, sizes).
	Prior []Finding
	// Broken says workflow.yaml is unusable: only Prior is reported.
	Broken bool
}

// Lint runs every rule over a loaded workflow and returns the findings,
// deterministically ordered: workflow-level first, then by stage position,
// rule and message. It is pure: it reads nothing.
func Lint(in LintInput) []Finding {
	out := slices.Clone(in.Prior)
	if !in.Broken {
		out = append(out, lintLoaded(in)...)
	}
	return finalize(out, in.Loaded.Def.Stages)
}

func lintLoaded(in LintInput) []Finding {
	l := in.Loaded
	var out []Finding

	// Protocols named in workflow.yaml must exist.
	for _, name := range l.Def.Protocols {
		if !in.Protocols[name] {
			out = append(out, errFinding("unknown-protocol", "", "protocol %q not found (expected _protocols/%s.md)", name, name))
		}
	}

	if l.Def.Extends != "" {
		out = append(out, warnFinding("base-skipped", "", "this workflow extends %s: rules that depend on the base workflow were not checked", l.Def.Extends))
		out = append(out, lintOverrideSecrets(l)...)
		out = append(out, lintOverrideModels(l)...)
		return out
	}

	// Stages run in the order of workflow.yaml's stages list, whatever the
	// order the loader produced them in.
	order := map[string]int{}
	for i, id := range l.Def.Stages {
		if _, ok := order[id]; !ok {
			order[id] = i
		}
	}
	byListed := slices.Clone(l.Stages)
	sort.SliceStable(byListed, func(i, j int) bool {
		pi, oki := order[byListed[i].ID]
		pj, okj := order[byListed[j].ID]
		if oki != okj {
			return oki
		}
		return pi < pj
	})
	// A stage id listed twice is reported once and linted once.
	seen := map[string]bool{}
	var stages []Stage
	for _, s := range byListed {
		if seen[s.ID] {
			continue
		}
		seen[s.ID] = true
		stages = append(stages, s)
	}
	listed := map[string]bool{}
	for _, id := range l.Def.Stages {
		if listed[id] {
			out = append(out, errFinding("duplicate-stage", id, "stage %q is listed more than once in stages", id))
		}
		listed[id] = true
	}

	known := map[string]bool{}
	for _, id := range in.Failed {
		known[id] = true
	}
	for _, id := range l.Def.Stages {
		known[id] = true
	}
	e := fromLoaded(Loaded{Def: l.Def, Stages: stages, Source: l.Source, Dir: l.Dir}, Local)
	out = append(out, structuralFindings(e, known)...)

	for _, s := range e.Stages {
		out = append(out, lintShortInstructions(s)...)
		out = append(out, lintStageSecrets(s)...)
	}
	out = append(out, lintTextSecrets("workflow.yaml", "", l.Def.Description)...)

	// These rules read other stages' outputs, so they need every stage.
	if len(in.Failed) == 0 {
		out = append(out, lintInputs(e)...)
		out = append(out, lintApprovals(e)...)
		out = append(out, lintHumanGate(e)...)
	}
	return out
}

func lintShortInstructions(s Stage) []Finding {
	n := len(strings.Fields(s.Instructions))
	switch {
	case n == 0:
		return []Finding{warnFinding("short-instructions", s.ID, "stage %s has empty or missing instructions", s.ID)}
	case n < minInstructionWords:
		return []Finding{warnFinding("short-instructions", s.ID, "stage %s instructions have only %d word(s) (under %d); the agent has little to go on", s.ID, n, minInstructionWords)}
	}
	return nil
}

var mdMention = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9._-]*\.md`)

// lintInputs reports inputs nobody produces and artifacts the instructions
// mention, and could read, without declaring them. A stage may list its own
// output as an input (it re-reads its previous run).
func lintInputs(e Effective) []Finding {
	var out []Finding
	producer := map[string]int{}
	for i, s := range e.Stages {
		for _, o := range s.Outputs {
			if _, dup := producer[o]; !dup {
				producer[o] = i
			}
		}
	}
	// A stage can only read what exists before it runs: the ticket files and
	// the outputs of earlier stages. Mentions of later outputs ("plan.md will
	// cite these ids") are not reads, so they are not flagged.
	readable := func(a string, before int) bool {
		if slices.Contains(ticketArtifacts, a) {
			return true
		}
		p, ok := producer[a]
		return ok && p < before
	}
	for i, s := range e.Stages {
		for _, in := range s.Inputs {
			if slices.Contains(ticketArtifacts, in) {
				continue
			}
			p, ok := producer[in]
			switch {
			case !ok:
				out = append(out, warnFinding("unproduced-input", s.ID, "stage %s reads %s, but no stage produces it", s.ID, in))
			case p > i:
				out = append(out, warnFinding("unproduced-input", s.ID, "stage %s reads %s, which is only produced by stage %s, and that stage runs after it", s.ID, in, e.Stages[p].ID))
			}
		}
		declared := append(slices.Clone(s.Inputs), s.Outputs...)
		mentioned := map[string]bool{}
		for _, m := range mdMention.FindAllString(s.Instructions, -1) {
			if readable(m, i) && !slices.Contains(declared, m) {
				mentioned[m] = true
			}
		}
		names := make([]string, 0, len(mentioned))
		for m := range mentioned {
			names = append(names, m)
		}
		sort.Strings(names)
		for _, m := range names {
			out = append(out, warnFinding("undeclared-input", s.ID, "stage %s instructions mention %s, but it is not listed in the stage's inputs", s.ID, m))
		}
	}
	return out
}

// lintApprovals reports approval gates that block nothing. The last stage is
// exempt: its approval is a final sign-off.
func lintApprovals(e Effective) []Finding {
	var out []Finding
	for i, s := range e.Stages {
		if s.Approval != ApprovalAfter || i == len(e.Stages)-1 {
			continue
		}
		used := false
		for _, o := range e.Stages {
			for _, d := range o.DependsOn {
				if d.Stage == s.ID && d.Requires == RequiresApproved {
					used = true
				}
			}
		}
		if !used {
			out = append(out, warnFinding("unused-approval", s.ID, "stage %s needs approval, but no stage depends on it with requires: approved, so approving it blocks nothing", s.ID))
		}
	}
	return out
}

// lintHumanGate warns when a workflow never stops for the developer.
func lintHumanGate(e Effective) []Finding {
	if len(e.Stages) == 0 {
		return nil
	}
	for _, s := range e.Stages {
		if s.Approval == ApprovalAfter || strings.Contains(strings.ToLower(s.Instructions), "checkpoint") {
			return nil
		}
	}
	return []Finding{warnFinding("no-human-gate", "", "no stage has an approval gate or mentions a checkpoint: the developer is never asked to confirm anything")}
}

// printable makes untrusted text safe to print: control characters (terminal
// escapes, newlines) and invisible format characters (such as bidi
// overrides) are replaced, and whitespace runs collapse to one space.
func printable(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return '?'
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// finalize makes messages single-line, removes duplicates and sorts.
func finalize(fs []Finding, order []string) []Finding {
	pos := map[string]int{}
	for i, id := range order {
		if _, ok := pos[id]; !ok {
			pos[id] = i
		}
	}
	rank := func(stage string) int {
		if stage == "" {
			return -1
		}
		if p, ok := pos[stage]; ok {
			return p
		}
		return len(order)
	}
	seen := map[Finding]bool{}
	out := make([]Finding, 0, len(fs))
	for _, f := range fs {
		f.Rule, f.Stage, f.Message = printable(f.Rule), printable(f.Stage), printable(f.Message)
		if seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if ra, rb := rank(a.Stage), rank(b.Stage); ra != rb {
			return ra < rb
		}
		if a.Stage != b.Stage {
			return a.Stage < b.Stage
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Message < b.Message
	})
	return out
}

// lintOverrideModels checks the model values of a workflow that extends
// another one: overrides.model, each overrides.stages.<id>.model and the model
// of each added stage. A top-level model is an error there, because it would
// be ignored. The shape rule is the one Validate applies.
func lintOverrideModels(l Loaded) []Finding {
	var out []Finding
	const hint = "(want a lower-case name such as haiku, sonnet or opus)"
	if l.Def.Model != "" {
		out = append(out, errFinding("invalid-model", "", "model is not allowed in a workflow that extends another: set overrides.model instead"))
	}
	o := l.Def.Overrides
	if o == nil {
		return out
	}
	if o.Model != nil && !modelPattern.MatchString(*o.Model) {
		out = append(out, errFinding("invalid-model", "", "invalid overrides.model %q %s", *o.Model, hint))
	}
	ids := make([]string, 0, len(o.Stages))
	for id := range o.Stages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if m := o.Stages[id].Model; m != nil && !modelPattern.MatchString(*m) {
			out = append(out, errFinding("invalid-model", id, "stage %s: invalid model %q %s", id, *m, hint))
		}
	}
	for _, a := range o.AddStages {
		if a.Stage.Model != "" && !modelPattern.MatchString(a.Stage.Model) {
			out = append(out, errFinding("invalid-model", a.Stage.ID, "stage %s: invalid model %q %s", a.Stage.ID, a.Stage.Model, hint))
		}
	}
	return out
}
