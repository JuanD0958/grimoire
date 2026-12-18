package fsstore

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// Draft limits (ADR-0016 item 3: the draft is untrusted).
const (
	MaxDraftFileBytes = 256 << 10
	MaxDraftBytes     = 2 << 20
	MaxDraftFiles     = 200
)

// Draft is a draft workflow folder read into memory.
type Draft struct {
	Snapshot workflow.Snapshot
	// ID and Stages come from workflow.yaml.
	ID     string
	Stages []string
}

// draftExts are the only accepted file extensions.
var draftExts = map[string]bool{".md": true, ".yaml": true, ".yml": true}

// draftLayout is the one table of what a draft may contain. Widen it here
// (for example for skills/, #9); history and restore copy folders generically.
//
// A path is accepted when it is workflow.yaml, stages/<id>/stage.yaml or
// stages/<id>/<name>.md.
func draftFileAllowed(rel string) bool {
	parts := strings.Split(rel, "/")
	switch {
	case rel == workflow.WorkflowFile:
		return true
	case len(parts) == 3 && parts[0] == "stages":
		return parts[2] == "stage.yaml" || path.Ext(parts[2]) == ".md"
	}
	return false
}

// draftDirAllowed reports whether a folder may exist (and be entered).
func draftDirAllowed(rel string) bool {
	parts := strings.Split(rel, "/")
	return rel == "stages" || (len(parts) == 2 && parts[0] == "stages")
}

// ReadDraft implements ports.WorkflowInstaller.
func (h *Home) ReadDraft(dir string) (workflow.Snapshot, []workflow.DraftIssue, error) {
	d, issues, err := ReadDraft(dir)
	return d.Snapshot, issues, err
}

// DraftInfo implements ports.WorkflowInstaller: the id and stage ids a
// snapshot's workflow.yaml declares.
func (h *Home) DraftInfo(s workflow.Snapshot) (id string, stages []string, issues []workflow.DraftIssue) {
	return parseDraftMeta(s)
}

// ReadDraft reads dir once, without following symlinks, into a snapshot.
// Every rule violation is returned as an issue (all of them, sorted by
// path); a draft with issues has an empty snapshot. The error is for a
// folder that cannot be read at all.
func ReadDraft(dir string) (Draft, []workflow.DraftIssue, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return Draft{}, nil, err
	}
	fi, err := os.Lstat(root)
	if err != nil {
		return Draft{}, nil, fmt.Errorf("%w: %s: %w", ErrNotWorkflowDir, dir, err)
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
		return Draft{}, nil, fmt.Errorf("%w: %s is not a plain folder", ErrNotWorkflowDir, dir)
	}
	r := &draftReader{root: root, seen: map[string]string{}}
	if err := r.walk(""); err != nil {
		return Draft{}, nil, err
	}
	if r.count > MaxDraftFiles {
		r.add("", fmt.Sprintf("the draft has %d files; the limit is %d", r.count, MaxDraftFiles))
	}
	if r.total > MaxDraftBytes {
		r.add("", fmt.Sprintf("the draft is %d bytes; the limit is %d", r.total, MaxDraftBytes))
	}
	snap := workflow.NewSnapshot(r.files)
	if _, ok := snap.File(workflow.WorkflowFile); !ok && len(r.issues) == 0 {
		r.add(workflow.WorkflowFile, "missing")
	}
	var d Draft
	if len(r.issues) == 0 {
		var metaIssues []workflow.DraftIssue
		d.ID, d.Stages, metaIssues = parseDraftMeta(snap)
		r.issues = append(r.issues, metaIssues...)
	}
	if len(r.issues) > 0 {
		sort.SliceStable(r.issues, func(i, j int) bool { return r.issues[i].Path < r.issues[j].Path })
		return Draft{}, r.issues, nil
	}
	d.Snapshot = snap
	return d, nil, nil
}

type draftReader struct {
	root   string
	files  []workflow.File
	issues []workflow.DraftIssue
	count  int
	total  int64
	seen   map[string]string // lowercased path → path
}

func (r *draftReader) add(rel, reason string) {
	r.issues = append(r.issues, workflow.DraftIssue{Path: workflow.SafeText(rel), Reason: workflow.SafeText(reason)})
}

func (r *draftReader) walk(rel string) error {
	entries, err := os.ReadDir(filepath.Join(r.root, filepath.FromSlash(rel)))
	if err != nil {
		return err
	}
	for _, e := range entries {
		er := path.Join(rel, e.Name())
		if prev, dup := r.seen[strings.ToLower(er)]; dup {
			r.add(er, "same path as "+prev+" apart from letter case")
			continue
		}
		r.seen[strings.ToLower(er)] = er
		switch {
		case strings.HasPrefix(e.Name(), "."):
			r.add(er, "hidden files and folders are not allowed")
		case e.Type()&fs.ModeSymlink != 0:
			r.add(er, "symlinks are not allowed")
		case e.IsDir():
			switch {
			case er == "_protocols":
				r.add(er, "shared protocols can't be part of a draft (list them by name in workflow.yaml)")
			case er == "skills":
				r.add(er, "skills are not supported in drafts")
			case !draftDirAllowed(er):
				r.add(er, "folder is not part of the workflow layout")
			default:
				if err := r.walk(er); err != nil {
					return err
				}
			}
		case !e.Type().IsRegular():
			r.add(er, "not a regular file")
		default:
			r.file(er)
		}
	}
	return nil
}

func (r *draftReader) file(rel string) {
	r.count++
	if !draftExts[strings.ToLower(path.Ext(rel))] {
		r.add(rel, "only .md, .yaml and .yml files are allowed")
		return
	}
	if !draftFileAllowed(rel) {
		r.add(rel, "file is not part of the workflow layout (workflow.yaml, stages/<id>/stage.yaml, stages/<id>/*.md)")
		return
	}
	data, why := readPlain(filepath.Join(r.root, filepath.FromSlash(rel)))
	if why != "" {
		r.add(rel, why)
		return
	}
	r.total += int64(len(data))
	r.files = append(r.files, workflow.File{Path: rel, Data: data})
}

// readPlain reads a regular file that is not a symlink, even if it was
// swapped after the directory listing, and bounds its size.
func readPlain(p string) ([]byte, string) {
	before, err := os.Lstat(p)
	if err != nil || !before.Mode().IsRegular() {
		return nil, "not a regular file"
	}
	if before.Size() > MaxDraftFileBytes {
		return nil, fmt.Sprintf("file is %d bytes; the limit is %d", before.Size(), MaxDraftFileBytes)
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, "cannot be read"
	}
	defer func() { _ = f.Close() }()
	after, err := f.Stat()
	if err != nil || !os.SameFile(before, after) {
		return nil, "changed while it was read"
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxDraftFileBytes+1))
	if err != nil {
		return nil, "cannot be read"
	}
	if len(b) > MaxDraftFileBytes {
		return nil, fmt.Sprintf("file is larger than %d bytes", MaxDraftFileBytes)
	}
	return b, ""
}

// parseDraftMeta reads workflow.yaml's id and stage list and rejects the
// keys a draft may not use.
func parseDraftMeta(s workflow.Snapshot) (id string, stages []string, issues []workflow.DraftIssue) {
	data, ok := s.File(workflow.WorkflowFile)
	if !ok {
		return "", nil, []workflow.DraftIssue{{Path: workflow.WorkflowFile, Reason: "missing"}}
	}
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		return "", nil, []workflow.DraftIssue{{Path: workflow.WorkflowFile, Reason: workflow.SafeText("is not valid YAML: " + oneLine(err))}}
	}
	for _, k := range []string{"extends", "overrides"} {
		if _, has := m[k]; has {
			issues = append(issues, workflow.DraftIssue{Path: workflow.WorkflowFile, Reason: k + " is not allowed in a draft"})
		}
	}
	id, _ = m["id"].(string)
	if list, ok := m["stages"].([]any); ok {
		for _, x := range list {
			if sid, ok := x.(string); ok {
				stages = append(stages, sid)
			}
		}
	}
	return id, stages, issues
}
