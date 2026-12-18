package workflow

import (
	"fmt"
	"strings"
)

// CreatorRequestFile is the hint file Grimoire writes into a creator task's
// folder (see docs/architecture/workflow-engine.md).
const CreatorRequestFile = "workflow-request.md"

// CreatorInstallStage is the creator stage whose approval installs the draft.
const CreatorInstallStage = "install"

// CreatorMode is what a creator session is asked to do.
type CreatorMode string

// The modes of the workflow creator.
const (
	CreatorCreate  CreatorMode = "create"
	CreatorEdit    CreatorMode = "edit"
	CreatorRestore CreatorMode = "restore"
)

// CreatorRequest is the content of workflow-request.md: a mode and, for edit
// and restore, the id of an installed custom workflow.
type CreatorRequest struct {
	Mode     CreatorMode
	Workflow string
}

// Validate checks that the request can be rendered safely: a known mode, no
// workflow for create, and an id that cannot carry extra lines for the others.
func (r CreatorRequest) Validate() error {
	switch r.Mode {
	case CreatorCreate:
		if r.Workflow != "" {
			return fmt.Errorf("a create request has no workflow id")
		}
	case CreatorEdit, CreatorRestore:
		if !ValidID(r.Workflow) || IsProtected(r.Workflow) {
			return fmt.Errorf("workflow id %q is not valid for %s", r.Workflow, r.Mode)
		}
	default:
		return fmt.Errorf("unknown creator mode %q", r.Mode)
	}
	return nil
}

// Render returns the file content. It fails when Validate does.
func (r CreatorRequest) Render() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Workflow request\n\nWritten by Grimoire. The creator confirms it with the developer.\n\n")
	fmt.Fprintf(&b, "mode: %s\n", r.Mode)
	if r.Workflow != "" {
		fmt.Fprintf(&b, "workflow: %s\n", r.Workflow)
	}
	return b.String(), nil
}

// ParseCreatorRequest reads a hint file. Only `mode:` and `workflow:` lines
// count; anything else is ignored (the file is data, not instructions). The
// result is validated.
func ParseCreatorRequest(content string) (CreatorRequest, error) {
	var r CreatorRequest
	for _, line := range strings.Split(content, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "mode":
			r.Mode = CreatorMode(strings.TrimSpace(v))
		case "workflow":
			r.Workflow = strings.TrimSpace(v)
		}
	}
	if err := r.Validate(); err != nil {
		return CreatorRequest{}, err
	}
	return r, nil
}
