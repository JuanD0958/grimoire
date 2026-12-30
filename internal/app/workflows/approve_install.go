package workflows

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// draftFolder is where the creator writes the workflow, inside the task folder.
const draftFolder = "draft"

var (
	// ErrDraftNotReviewed means approval was attempted without the hash of a
	// draft the developer was shown (or the draft can't be installed).
	ErrDraftNotReviewed = errors.New("review the draft first: approving needs the hash of an installable draft")
	// ErrAlreadyInstalled means a create session's draft names an installed workflow.
	ErrAlreadyInstalled = errors.New("a workflow with this id is already installed")
)

// draftChangedError is what the developer sees when the draft is no longer
// the one that was reviewed. It matches ErrHashMismatch with errors.Is but
// does not print that error's text, which talks about an approval that has
// not happened yet.
type draftChangedError struct{ cause error }

func (e draftChangedError) Error() string {
	return "the draft changed after it was shown: review it again"
}
func (e draftChangedError) Unwrap() error { return e.cause }

// ApproveOptions are the extra inputs of ApproveStage.
type ApproveOptions struct {
	// DraftHash is the content hash of the draft the developer was shown
	// (DraftReview.Hash). Required to approve the creator's install stage.
	// For the auditor's accept stage it is AuditReview.Hash.
	DraftHash string
	// Auto approves the auditor's accept stage of a re-score without a review
	// (nothing is installed and no hash was shown). It is refused for any other
	// stage and for an audit that isn't a re-score.
	Auto bool
}

// DraftReview is what Grimoire read from a creator task's draft folder, for
// the approval screen. It is computed by Grimoire, not by the agent.
type DraftReview struct {
	Mode workflow.CreatorMode
	ID   string
	// Hash is the content hash an approval must quote. It is empty when the
	// draft can't be installed (see Problems and Errors).
	Hash string
	// Replaces is the installed version the install would replace; empty for
	// a new workflow.
	Replaces string
	// SameAsInstalled says the draft is identical to the installed workflow:
	// installing changes nothing and approving only records the approval.
	SameAsInstalled bool
	Stages          []string
	Errors          []workflow.Finding
	Warnings        []workflow.Finding
	// Problems say why the draft can't be installed (unreadable draft, id
	// rules, mode rules).
	Problems []string
}

// Blockers lists what stops the draft from being installed.
func (r DraftReview) Blockers() []string {
	out := append([]string(nil), r.Problems...)
	for _, f := range r.Errors {
		out = append(out, fmt.Sprintf("lint %s: %s", f.Rule, f.Message))
	}
	return out
}

// creatorRequest reads the task's hint file; a missing file means create.
func (s *Service) creatorRequest(env environment.Environment, key string) (workflow.CreatorRequest, error) {
	b, err := s.tasks.ReadArtifact(env.Path, key, workflow.CreatorRequestFile)
	if errors.Is(err, fs.ErrNotExist) {
		return workflow.CreatorRequest{Mode: workflow.CreatorCreate}, nil
	}
	if err != nil {
		return workflow.CreatorRequest{}, err
	}
	req, err := workflow.ParseCreatorRequest(string(b))
	if err != nil {
		return workflow.CreatorRequest{}, fmt.Errorf("%s: %w", workflow.CreatorRequestFile, err)
	}
	return req, nil
}

// creatorCheck is the rule the session's mode puts on the draft's id.
func creatorCheck(req workflow.CreatorRequest) draftCheck {
	return func(id string, exists, same bool) error {
		switch req.Mode {
		case workflow.CreatorEdit:
			if id != req.Workflow {
				return fmt.Errorf("this session edits %q but the draft's id is %q", req.Workflow, id)
			}
			if !exists {
				return fmt.Errorf("%q is no longer installed, so there is nothing to edit", id)
			}
		case workflow.CreatorCreate:
			// An identical draft is allowed: it is what a retry looks like
			// after the install was committed but the approval was not saved.
			if exists && !same {
				return fmt.Errorf("%w: %q (start an edit session with e to change it)", ErrAlreadyInstalled, id)
			}
		}
		return nil
	}
}

// ReviewDraft reads <task folder>/draft once and reports what installing it
// would do. It never fails for a bad draft: the reasons are in Problems.
func (s *Service) ReviewDraft(ctx context.Context, env environment.Environment, key string) (DraftReview, error) {
	r, err := s.reviewDraft(ctx, env, key)
	// The draft is the agent's: nothing in the review may carry control
	// characters into the developer's terminal.
	r.ID, r.Replaces = workflow.SafeText(r.ID), workflow.SafeText(r.Replaces)
	for i, st := range r.Stages {
		r.Stages[i] = workflow.SafeText(st)
	}
	for i, p := range r.Problems {
		r.Problems[i] = workflow.SafeText(p)
	}
	return r, err
}

func (s *Service) reviewDraft(ctx context.Context, env environment.Environment, key string) (DraftReview, error) {
	var r DraftReview
	req, err := s.creatorRequest(env, key)
	if err != nil {
		r.Problems = append(r.Problems, err.Error())
		return r, nil
	}
	r.Mode = req.Mode
	if req.Mode == workflow.CreatorRestore {
		r.Problems = append(r.Problems, "restore sessions can't be installed from here yet")
		return r, nil
	}
	if s.installer == nil {
		return r, ErrNoInstaller
	}
	dir, err := s.tasks.TaskDir(env.Path, key)
	if err != nil {
		return r, err
	}
	snap, issues, err := s.installer.ReadDraft(filepath.Join(dir, draftFolder))
	if err != nil {
		r.Problems = append(r.Problems, "the draft can't be read: "+err.Error())
		return r, nil
	}
	if len(issues) == 0 {
		r.ID, r.Stages, issues = s.installer.DraftInfo(snap)
	}
	for _, i := range issues {
		r.Problems = append(r.Problems, i.String())
	}
	if len(issues) > 0 {
		return r, nil
	}
	if err := workflow.CheckNewID(r.ID, nil); err != nil {
		r.Problems = append(r.Problems, err.Error())
		return r, nil
	}
	inst, err := s.installer.Installed(r.ID)
	if err != nil {
		return r, err
	}
	if inst.Exists && !inst.Custom {
		r.Problems = append(r.Problems, fmt.Sprintf("%q exists but is not a custom workflow; Grimoire won't overwrite it", r.ID))
	}
	r.SameAsInstalled = inst.Exists && workflow.ContentHash(inst.Snapshot) == workflow.ContentHash(snap)
	if err := creatorCheck(req)(r.ID, inst.Exists, r.SameAsInstalled); err != nil {
		r.Problems = append(r.Problems, err.Error())
	}
	if inst.Exists {
		r.Replaces = inst.Version
	}
	findings, err := s.installer.LintSnapshot(snap)
	if err != nil {
		return r, err
	}
	for _, f := range safeFindings(findings) {
		if f.Severity == workflow.SeverityError {
			r.Errors = append(r.Errors, f)
		} else {
			r.Warnings = append(r.Warnings, f)
		}
	}
	if len(r.Problems) == 0 && len(r.Errors) == 0 {
		r.Hash = workflow.ContentHash(snap)
	}
	return r, nil
}

// installCreatorDraft installs <task folder>/draft for a creator task, from
// one read of the folder, only if its hash is the one the developer was
// shown. installMD is the content of install.md, where the optional change
// note is. It returns a one-line summary.
func (s *Service) installCreatorDraft(ctx context.Context, env environment.Environment, key, installMD, hash string) (string, error) {
	req, err := s.creatorRequest(env, key)
	if err != nil {
		return "", err
	}
	if req.Mode == workflow.CreatorRestore {
		return "", errors.New("nothing to install: restore sessions can't be approved here yet")
	}
	if s.installer == nil {
		return "", ErrNoInstaller
	}
	if hash == "" {
		// Say why there is no hash to quote when the draft can't be installed.
		if r, err := s.ReviewDraft(ctx, env, key); err == nil {
			if why := r.Blockers(); len(why) > 0 {
				return "", fmt.Errorf("%w: %s", ErrDraftNotReviewed, strings.Join(why, "; "))
			}
		}
		return "", ErrDraftNotReviewed
	}
	dir, err := s.tasks.TaskDir(env.Path, key)
	if err != nil {
		return "", err
	}
	res, err := s.installDraft(ctx, InstallRequest{
		DraftDir: filepath.Join(dir, draftFolder), ExpectedHash: hash, Note: changeNote(installMD),
	}, creatorCheck(req))
	if err != nil {
		if errors.Is(err, ErrHashMismatch) {
			return "", draftChangedError{cause: err}
		}
		return "", err
	}
	return installSummary(res), nil
}

// headingLine matches a Markdown heading line.
var headingLine = regexp.MustCompile(`^#{1,6}\s`)

// changeNote returns the first line under "## Change note" in install.md. An
// empty note, "none" and the template's parenthesized hint mean no note.
func changeNote(md string) string {
	in := false
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if headingLine.MatchString(t) {
			in = strings.EqualFold(strings.TrimSpace(strings.TrimLeft(t, "#")), "change note")
			continue
		}
		if !in || t == "" {
			continue
		}
		if strings.EqualFold(strings.TrimRight(t, "."), "none") || (strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")")) {
			return ""
		}
		return t
	}
	return ""
}

func installSummary(r InstallResult) string {
	var b strings.Builder
	if r.NoOp {
		fmt.Fprintf(&b, "%s: nothing changed, version %s kept", workflow.SafeText(r.ID), r.Version)
	} else {
		fmt.Fprintf(&b, "%s installed as version %s", workflow.SafeText(r.ID), r.Version)
	}
	if n := len(r.Warnings); n > 0 {
		fmt.Fprintf(&b, " · %d lint warning(s)", n)
	}
	for _, w := range r.InFlight {
		b.WriteString(" · " + w.Message())
	}
	for _, n := range r.Notices {
		b.WriteString(" · " + workflow.SafeText(n))
	}
	return b.String()
}
