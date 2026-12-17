package fsstore

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// MaxLintFileSize is the largest workflow file the linter reads. A skill
// bigger than this is not runnable, and a draft is untrusted input.
const MaxLintFileSize = 1 << 20

// ErrNotWorkflowDir means the folder given to LintLoad cannot be linted at
// all: it is missing, not a folder, or has no workflow.yaml.
var ErrNotWorkflowDir = errors.New("not a workflow folder")

type lintLoader struct {
	root   string
	prior  []workflow.Finding
	failed []string
}

func (ll *lintLoader) errf(rule, stage, format string, a ...any) {
	ll.prior = append(ll.prior, workflow.Finding{Rule: rule, Severity: workflow.SeverityError, Stage: stage, Message: fmt.Sprintf(format, a...)})
}

func (ll *lintLoader) warnf(rule, stage, format string, a ...any) {
	ll.prior = append(ll.prior, workflow.Finding{Rule: rule, Severity: workflow.SeverityWarning, Stage: stage, Message: fmt.Sprintf(format, a...)})
}

// read reads the file at elems below the workflow folder, refusing anything
// that resolves outside it, is not a regular file, or is too large. A missing
// file is (nil, false, true). When the file is refused a finding is recorded
// and ok is false.
func (ll *lintLoader) read(stage, display string, elems ...string) (data []byte, exists, ok bool) {
	p, err := SafeJoin(ll.root, elems...)
	if err != nil {
		switch {
		case errors.Is(err, ErrOutsideRoot):
			ll.errf("path-escape", stage, "%s resolves outside the workflow folder and was not read", display)
		case errors.Is(err, fs.ErrNotExist):
			// SafeJoin accepts missing paths, so this is a dangling symlink.
			ll.brokenLink(stage, display, filepath.Join(append([]string{ll.root}, elems...)...))
		default:
			ll.errf("schema", stage, "%s cannot be read: %s", display, oneLine(err))
		}
		return nil, true, false
	}
	st, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, true
	}
	if err != nil {
		ll.errf("schema", stage, "%s cannot be read: %s", display, oneLine(err))
		return nil, true, false
	}
	if st.IsDir() {
		ll.errf("schema", stage, "%s is a folder, expected a file", display)
		return nil, true, false
	}
	// A named pipe or device would block the read forever.
	if !st.Mode().IsRegular() {
		ll.errf("schema", stage, "%s is not a regular file and was not read", display)
		return nil, true, false
	}
	if st.Size() > MaxLintFileSize {
		ll.errf("file-too-large", stage, "%s is %d bytes (limit %d) and was not read", display, st.Size(), MaxLintFileSize)
		return nil, true, false
	}
	f, err := os.Open(p)
	if err != nil {
		ll.errf("schema", stage, "%s cannot be read: %s", display, oneLine(err))
		return nil, true, false
	}
	defer f.Close()
	// The file may have grown since the stat: never read past the limit.
	data, err = io.ReadAll(io.LimitReader(f, MaxLintFileSize+1))
	if err != nil {
		ll.errf("schema", stage, "%s cannot be read: %s", display, oneLine(err))
		return nil, true, false
	}
	if len(data) > MaxLintFileSize {
		ll.errf("file-too-large", stage, "%s is over the %d byte limit and was not read", display, MaxLintFileSize)
		return nil, true, false
	}
	return data, true, true
}

// brokenLink records a symlink whose target does not exist: a path-escape
// when the target lies outside the workflow folder, otherwise a schema error.
func (ll *lintLoader) brokenLink(stage, display, link string) {
	if target, err := os.Readlink(link); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(link), target)
		}
		if !within(filepath.Clean(target), filepath.Clean(ll.root)) {
			ll.errf("path-escape", stage, "%s is a broken link to a path outside the workflow folder and was not read", display)
			return
		}
	}
	ll.errf("schema", stage, "%s is a broken symlink", display)
}

// oneLine flattens an error into one short line.
func oneLine(err error) string {
	var ve *jsonschema.ValidationError
	msg := err.Error()
	if errors.As(err, &ve) {
		var parts []string
		for _, l := range strings.Split(msg, "\n") {
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "- ") {
				parts = append(parts, strings.TrimPrefix(l, "- "))
			}
		}
		if len(parts) > 0 {
			msg = strings.Join(parts, "; ")
		}
	}
	msg = strings.Join(strings.Fields(msg), " ")
	if r := []rune(msg); len(r) > 300 {
		msg = string(r[:300]) + "…"
	}
	return msg
}

// parse validates data against the schema and decodes it. Schema problems are
// findings, and the decoded value is still returned when it could be decoded.
// decoded is false when the YAML could not be decoded at all.
func (ll *lintLoader) parse(stage, display, schema string, data []byte, out any) (decoded bool) {
	verr := ValidateYAML(schema, data)
	uerr := yaml.Unmarshal(data, out)
	if verr != nil {
		ll.errf("schema", stage, "%s: %s", display, oneLine(verr))
	}
	return uerr == nil
}

// stageAt loads the stage in the folder dirElems. label names the stage in
// findings until its id is known; wantID, when set, must equal the stage.yaml id.
func (ll *lintLoader) stageAt(label, wantID string, dirElems ...string) (workflow.Stage, bool) {
	var s workflow.Stage
	display := path.Join(dirElems...)
	p, err := SafeJoin(ll.root, dirElems...)
	switch {
	case errors.Is(err, ErrOutsideRoot):
		ll.errf("path-escape", label, "%s resolves outside the workflow folder and was not read", display)
		return s, false
	case err != nil:
		ll.errf("missing-stage", label, "stage %s: %s/ does not exist", label, display)
		return s, false
	}
	if st, err := os.Stat(p); err != nil || !st.IsDir() {
		ll.errf("missing-stage", label, "stage %s: %s/ does not exist", label, display)
		return s, false
	}
	data, exists, ok := ll.read(label, display+"/stage.yaml", append(append([]string{}, dirElems...), "stage.yaml")...)
	if !ok {
		return s, false
	}
	if !exists {
		ll.errf("missing-stage", label, "stage %s: %s/stage.yaml does not exist", label, display)
		return s, false
	}
	if !ll.parse(label, display+"/stage.yaml", SchemaStage, data, &s) {
		return s, false
	}
	if wantID != "" && s.ID != wantID {
		ll.errf("stage-id-mismatch", wantID, "%s/stage.yaml has id %q but the folder is %q", display, s.ID, wantID)
		s.ID = wantID
	}
	if wantID == "" && s.ID == "" {
		s.ID = label
	}
	for _, f := range []struct {
		name string
		dst  *string
	}{{"instructions.md", &s.Instructions}, {"template.md", &s.Template}} {
		b, _, ok := ll.read(s.ID, display+"/"+f.name, append(append([]string{}, dirElems...), f.name)...)
		if !ok {
			return s, false
		}
		*f.dst = string(b)
	}
	return s, true
}

// LintLoad reads the workflow folder dir leniently, for the linter: every
// problem it can see becomes a finding, and whatever could be read is kept.
// home is the Grimoire home (read only, may be empty) whose shared protocols
// are accepted as well as the sibling _protocols folder and the embedded ones.
func LintLoad(dir, home string) (workflow.LintInput, error) {
	var in workflow.LintInput
	abs, err := filepath.Abs(ExpandHome(dir))
	if err != nil {
		return in, err
	}
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		return in, fmt.Errorf("%w: %s is not a folder", ErrNotWorkflowDir, dir)
	}
	if st, err := os.Stat(filepath.Join(abs, "workflow.yaml")); err != nil || st.IsDir() {
		return in, fmt.Errorf("%w: %s has no workflow.yaml", ErrNotWorkflowDir, dir)
	}
	ll := &lintLoader{root: abs}
	in.Protocols = lintProtocolNames(abs, home)

	data, _, ok := ll.read("", "workflow.yaml", "workflow.yaml")
	var def workflow.Def
	if !ok || !ll.parse("", "workflow.yaml", SchemaWorkflow, data, &def) {
		in.Prior, in.Broken = ll.prior, true
		return in, nil
	}
	l := workflow.Loaded{Def: def, Source: workflow.Local, Dir: abs}

	if def.Extends != "" {
		ll.overrides(&l)
	} else {
		listed := map[string]bool{}
		for _, id := range def.Stages {
			if listed[id] {
				continue
			}
			listed[id] = true
			if s, ok := ll.stageAt(id, id, "stages", id); ok {
				l.Stages = append(l.Stages, s)
			} else {
				ll.failed = append(ll.failed, id)
			}
		}
		ll.unlisted(listed)
	}
	in.Loaded, in.Failed, in.Prior = l, ll.failed, ll.prior
	return in, nil
}

// overrides loads what an extending workflow brings itself: instruction files
// and added stage folders, confined to its folder.
func (ll *lintLoader) overrides(l *workflow.Loaded) {
	o := l.Def.Overrides
	if o == nil {
		return
	}
	ids := make([]string, 0, len(o.Stages))
	for id := range o.Stages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		ov := o.Stages[id]
		if ov.Instructions == nil {
			continue
		}
		if ov.Instructions.File == "" {
			ll.errf("schema", id, "stage %s: overrides instructions.file is empty", id)
			continue
		}
		b, exists, ok := ll.read(id, ov.Instructions.File, ov.Instructions.File)
		if ok && !exists {
			ll.errf("missing-stage", id, "stage %s: instructions file %s does not exist", id, ov.Instructions.File)
		}
		ov.Instructions.Text = string(b)
		o.Stages[id] = ov
	}
	for i, a := range o.AddStages {
		label := path.Base(filepath.ToSlash(a.Dir))
		if s, ok := ll.stageAt(label, "", a.Dir); ok {
			o.AddStages[i].Stage = s
		} else {
			ll.failed = append(ll.failed, label)
		}
	}
}

// unlisted warns about stage folders that workflow.yaml does not list.
func (ll *lintLoader) unlisted(listed map[string]bool) {
	p, err := SafeJoin(ll.root, "stages")
	if err != nil {
		return
	}
	entries, err := os.ReadDir(p)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || listed[name] {
			continue
		}
		if st, err := os.Stat(filepath.Join(p, name)); err != nil || !st.IsDir() {
			continue
		}
		ll.warnf("unlisted-stage", name, "stage folder %q is not listed in stages, so it never runs", name)
	}
}

// lintProtocolNames collects protocol names that exist in the folder next to
// the workflow, in the home, or in the embedded set. Nothing is created.
func lintProtocolNames(dir, home string) map[string]bool {
	names := map[string]bool{}
	add := func(texts map[string]string) {
		for n, t := range texts {
			if strings.TrimSpace(t) != "" {
				names[n] = true
			}
		}
	}
	if t, err := loadProtocols(filepath.Dir(dir)); err == nil {
		add(t)
	}
	if home != "" {
		if t, err := loadProtocols(filepath.Join(home, "workflows")); err == nil {
			add(t)
		}
	}
	if entries, err := fs.ReadDir(assets.Workflows, path.Join("workflows", ProtocolsDir)); err == nil {
		for _, e := range entries {
			if e.IsDir() || path.Ext(e.Name()) != ".md" {
				continue
			}
			if b, err := assets.Workflows.ReadFile(path.Join("workflows", ProtocolsDir, e.Name())); err == nil {
				add(map[string]string{strings.TrimSuffix(e.Name(), ".md"): string(b)})
			}
		}
	}
	return names
}
