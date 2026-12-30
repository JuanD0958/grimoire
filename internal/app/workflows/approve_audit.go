package workflows

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	udiff "github.com/aymanbagabas/go-udiff"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Names of the audit files in the task folder.
const (
	auditFile        = "audit.yaml"
	auditProposed    = "proposed"
	maintainerDiff   = "maintainer.diff"
	auditChangeNote  = "edited via workflow-auditor"
	maintainerPrefix = "assets/workflows/"
)

var (
	// ErrNoAuditStore means the service was built without an audit store.
	ErrNoAuditStore = errors.New("workflow audits are not available")
	// ErrAuditNotReviewed means approval was attempted without the hash of an
	// audit the developer was shown (or the audit can't be accepted).
	ErrAuditNotReviewed = errors.New("review the audit first: approving needs the hash of an acceptable audit")
)

// auditChangedError is what the developer sees when the audit is no longer the
// one that was reviewed.
type auditChangedError struct{ cause error }

func (e auditChangedError) Error() string {
	return "the audit changed after it was shown: review it again"
}
func (e auditChangedError) Unwrap() error { return e.cause }

// WithAuditStore sets the store of audit records.
func (s *Service) WithAuditStore(a ports.AuditStore) *Service {
	s.audits = a
	return s
}

// WithModel sets the model new sessions are configured with ("" when
// unknown), shown next to an audit record's reported model.
func (s *Service) WithModel(model string) *Service {
	s.model = model
	return s
}

// AuditDimensionReview is one dimension of a review.
type AuditDimensionReview struct {
	ID, Name string
	Weight   int
	Level    int
	Band     string
	Reason   string
}

// AuditReview is what Grimoire read from an audit task's folder, for the
// approval screen. It is computed by Grimoire, not by the agent; all text in
// it is escaped.
type AuditReview struct {
	ID   string
	Kind string
	// Mode is "audit" or "rescore" (see workflow.AuditModeRescore).
	Mode string
	// Hash is the content hash an approval must quote. It is empty when the
	// audit can't be accepted (see Problems and LintErrors).
	Hash  string
	Total int
	Band  string
	Model string
	// Dimensions are worst first, Findings most important first.
	Dimensions      []AuditDimensionReview
	FindingErrors   int
	FindingWarnings int
	Findings        []workflow.AuditFinding
	// HasProposal says proposed/ exists; Diff is its difference from the
	// installed workflow (empty when identical); SameAsInstalled says there is
	// nothing to install.
	HasProposal     bool
	Diff            string
	SameAsInstalled bool
	// Replaces is the installed version an install would replace.
	Replaces     string
	LintErrors   []workflow.Finding
	LintWarnings []workflow.Finding
	// Problems say why the audit can't be accepted.
	Problems []string
}

// Blockers lists what stops the audit from being accepted.
func (r AuditReview) Blockers() []string {
	out := append([]string(nil), r.Problems...)
	for _, f := range r.LintErrors {
		out = append(out, fmt.Sprintf("lint %s: %s", f.Rule, f.Message))
	}
	return out
}

// auditRead is everything one read of the task folder produced.
type auditRead struct {
	review   AuditReview
	req      workflow.AuditRequest
	report   workflow.AuditReport
	proposal *workflow.Snapshot // nil when there is no proposal
	inst     ports.InstalledWorkflow
	refHash  string // content hash of the workflow when the audit started (the request's base)
	propHash string
}

// ReviewAudit reads the task folder once and reports what accepting the audit
// would do. It never fails for a bad audit: the reasons are in Problems. For a
// built-in with a proposal it also writes maintainer.diff into the task folder.
func (s *Service) ReviewAudit(ctx context.Context, env environment.Environment, key string) (AuditReview, error) {
	rd, err := s.readAudit(ctx, env, key)
	r := rd.review
	r.ID = workflow.SafeText(r.ID)
	r.Replaces = workflow.SafeText(r.Replaces)
	for i, p := range r.Problems {
		r.Problems[i] = workflow.SafeText(p)
	}
	return r, err
}

func (s *Service) auditRequest(env environment.Environment, key string) (workflow.AuditRequest, error) {
	b, err := s.tasks.ReadArtifact(env.Path, key, workflow.AuditRequestFile)
	if err != nil {
		return workflow.AuditRequest{}, fmt.Errorf("%s: %w", workflow.AuditRequestFile, err)
	}
	return workflow.ParseAuditRequest(string(b))
}

func (s *Service) readAudit(ctx context.Context, env environment.Environment, key string) (auditRead, error) {
	var rd auditRead
	r := &rd.review
	if s.installer == nil {
		return rd, ErrNoInstaller
	}
	if s.audits == nil {
		return rd, ErrNoAuditStore
	}
	req, err := s.auditRequest(env, key)
	if err != nil {
		r.Problems = append(r.Problems, err.Error())
		return rd, nil
	}
	rd.req = req
	r.ID, r.Kind, r.Mode = req.Workflow, req.Kind, req.Mode
	dir, err := s.tasks.TaskDir(env.Path, key)
	if err != nil {
		return rd, err
	}

	raw, err := s.tasks.ReadArtifact(env.Path, key, auditFile)
	if err != nil {
		r.Problems = append(r.Problems, "audit.yaml can't be read: "+err.Error())
	} else if report, perr := s.audits.ParseAudit(raw); perr != nil {
		r.Problems = append(r.Problems, perr.Error())
	} else {
		rd.report = report.Sanitized()
		r.Problems = append(r.Problems, report.Validate()...)
		s.fillScore(r, rd.report)
	}

	rd.refHash = req.Base // the content that was audited, hashed by Grimoire when the audit started

	inst, err := s.installer.Installed(req.Workflow)
	if err != nil {
		return rd, err
	}
	rd.inst = inst
	r.Replaces = inst.Version

	prop, issues, perr := s.installer.ReadDraft(filepath.Join(dir, auditProposed))
	switch {
	case perr != nil && errors.Is(perr, fs.ErrNotExist):
		// no proposal: approving only stores the record
	case req.Mode == workflow.AuditModeRescore:
		r.Problems = append(r.Problems, "a re-score takes no proposal: remove proposed/")
	case perr != nil:
		r.Problems = append(r.Problems, "proposed/ can't be read: "+perr.Error())
	case len(issues) > 0:
		for _, i := range issues {
			r.Problems = append(r.Problems, "proposed/"+i.String())
		}
	default:
		s.reviewProposal(ctx, &rd, prop)
	}

	// The installed workflow must be the one that was audited (or, on a retry,
	// the proposal that was already installed).
	if inst.Exists && rd.refHash != "" {
		instHash := workflow.ContentHash(inst.Snapshot)
		if instHash != rd.refHash && (rd.proposal == nil || instHash != rd.propHash) {
			r.Problems = append(r.Problems, "the workflow changed since the audit started: run a new audit")
		}
	}
	if !inst.Exists {
		r.Problems = append(r.Problems, fmt.Sprintf("%q is no longer installed", req.Workflow))
	}
	switch req.Kind {
	case workflow.AuditCustom:
		if inst.Exists && !inst.Custom {
			r.Problems = append(r.Problems, fmt.Sprintf("%q is no longer a custom workflow", req.Workflow))
		}
	case workflow.AuditBuiltin:
		same := rd.proposal != nil && workflow.ContentHash(inst.Snapshot) == rd.propHash
		if inst.Exists && !inst.Builtin && (!inst.Custom || !same) {
			r.Problems = append(r.Problems, fmt.Sprintf("%q is no longer the seeded built-in", req.Workflow))
		}
	}

	if len(r.Problems) == 0 && len(r.LintErrors) == 0 {
		r.Hash = auditHash(raw, req, rd.propHash)
		if rd.proposal != nil && req.Kind == workflow.AuditBuiltin && r.Diff != "" {
			if err := s.tasks.WriteArtifact(env.Path, key, maintainerDiff, maintainerText(req.Workflow, inst.Snapshot, *rd.proposal)); err != nil {
				return rd, fmt.Errorf("write %s: %w", maintainerDiff, err)
			}
		}
	}
	return rd, nil
}

func (s *Service) fillScore(r *AuditReview, rep workflow.AuditReport) {
	r.Total, r.Band, r.Model = rep.Score(), workflow.Band(rep.Score()), rep.Model
	r.Findings = rep.RankedFindings()
	for _, f := range rep.Findings {
		if f.Severity == workflow.SeverityError {
			r.FindingErrors++
		} else {
			r.FindingWarnings++
		}
	}
	for _, d := range rep.DimensionRows() { // worst first
		r.Dimensions = append(r.Dimensions, AuditDimensionReview{ID: d.ID, Name: d.Name, Weight: d.Weight, Level: d.Level, Band: d.Band, Reason: d.Reason})
	}
}

// reviewProposal checks the proposal: id, lint and the diff from the installed
// workflow.
func (s *Service) reviewProposal(ctx context.Context, rd *auditRead, prop workflow.Snapshot) {
	r := &rd.review
	id, _, issues := s.installer.DraftInfo(prop)
	if len(issues) > 0 {
		for _, i := range issues {
			r.Problems = append(r.Problems, "proposed/"+i.String())
		}
		return
	}
	if id != rd.req.Workflow {
		r.Problems = append(r.Problems, fmt.Sprintf("proposed/ is for %q but this audit is for %q", id, rd.req.Workflow))
		return
	}
	findings, err := s.installer.LintSnapshot(prop)
	if err != nil {
		r.Problems = append(r.Problems, "the proposal can't be linted: "+err.Error())
		return
	}
	for _, f := range safeFindings(findings) {
		if f.Severity == workflow.SeverityError {
			r.LintErrors = append(r.LintErrors, f)
		} else {
			r.LintWarnings = append(r.LintWarnings, f)
		}
	}
	rd.proposal = &prop
	rd.propHash = workflow.ContentHash(prop)
	r.HasProposal = true
	r.SameAsInstalled = rd.inst.Exists && workflow.ContentHash(rd.inst.Snapshot) == rd.propHash
	r.Diff = snapshotDiff(rd.inst.Snapshot, normalizedVersion(prop, rd.inst.Version), "")
}

// normalizedVersion gives the proposal the installed workflow_version, so the
// diff does not show a version line that install stamps anyway.
func normalizedVersion(p workflow.Snapshot, version string) workflow.Snapshot {
	wf, ok := p.File(workflow.WorkflowFile)
	if !ok || version == "" {
		return p
	}
	return p.With(workflow.WorkflowFile, workflow.StampVersion(wf, version))
}

// snapshotDiff is a unified diff of two snapshots, files in path order.
// prefix is put before every path (a/ and b/ are added by the labels).
func snapshotDiff(oldS, newS workflow.Snapshot, prefix string) string {
	paths := map[string]bool{}
	for _, f := range oldS.Files {
		paths[f.Path] = true
	}
	for _, f := range newS.Files {
		paths[f.Path] = true
	}
	var names []string
	for p := range paths {
		names = append(names, p)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, p := range names {
		o, oOK := oldS.File(p)
		n, nOK := newS.File(p)
		if oOK && nOK && string(o) == string(n) {
			continue
		}
		oldLabel, newLabel := "a/"+path.Join(prefix, p), "b/"+path.Join(prefix, p)
		if !oOK {
			oldLabel = "/dev/null"
		}
		if !nOK {
			newLabel = "/dev/null"
		}
		b.WriteString(udiff.Unified(oldLabel, newLabel, string(o), string(n)))
	}
	return b.String()
}

// maintainerText is the diff a maintainer applies by hand in the Grimoire
// repository: paths under assets/workflows/<id>/, workflow_version untouched.
func maintainerText(id string, installed, proposal workflow.Snapshot) string {
	ver := ""
	if wf, ok := installed.File(workflow.WorkflowFile); ok {
		ver = versionOf(wf)
	}
	return snapshotDiff(installed, normalizedVersion(proposal, ver), maintainerPrefix+id)
}

func versionOf(wf []byte) string {
	for _, line := range strings.Split(string(wf), "\n") {
		if v, ok := strings.CutPrefix(line, "workflow_version:"); ok {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}

// auditHash binds an approval to the audit and the proposal that were shown.
func auditHash(raw []byte, req workflow.AuditRequest, propHash string) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00", req.Kind, req.Workflow, req.Base, len(raw))
	h.Write(raw)
	fmt.Fprintf(h, "\x00%s", propHash)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

// approveAudit stores the audit record and installs the proposal of an audit
// task, from one read of the task folder, only if its hash is the one the
// developer was shown. The install comes first: the record is stored only when
// it succeeded or had nothing to change. acceptMD is accept.md, where the
// optional change note is. It returns a one-line summary.
func (s *Service) approveAudit(ctx context.Context, env environment.Environment, key, acceptMD string, opts ApproveOptions) (notice, offer string, err error) {
	hash := opts.DraftHash
	// The base is checked and the install made under one lock, so an install
	// that lands in between can't be overwritten.
	s.installMu.Lock()
	defer s.installMu.Unlock()
	rd, err := s.readAudit(ctx, env, key)
	if err != nil {
		return "", "", err
	}
	if opts.Auto {
		// Only a re-score is stored without a review: it proposes nothing and
		// installs nothing, so no hash was shown or can be quoted.
		if rd.req.Mode != workflow.AuditModeRescore {
			return "", "", fmt.Errorf("%w: only a re-score is stored without a review", ErrAuditNotReviewed)
		}
		if rd.review.Hash == "" {
			return "", "", fmt.Errorf("%w: %s", ErrAuditNotReviewed, strings.Join(rd.review.Blockers(), "; "))
		}
	} else {
		if hash == "" {
			if why := rd.review.Blockers(); len(why) > 0 {
				return "", "", fmt.Errorf("%w: %s", ErrAuditNotReviewed, strings.Join(why, "; "))
			}
			return "", "", ErrAuditNotReviewed
		}
		if rd.review.Hash == "" {
			return "", "", fmt.Errorf("%w: %s", ErrAuditNotReviewed, strings.Join(rd.review.Blockers(), "; "))
		}
		if hash != rd.review.Hash {
			return "", "", auditChangedError{cause: fmt.Errorf("%w: approved %s, now %s", ErrHashMismatch, hash, rd.review.Hash)}
		}
	}
	id := rd.req.Workflow
	summary := ""
	if rd.proposal != nil && !rd.review.SameAsInstalled {
		note := changeNote(acceptMD)
		if note == "" {
			note = auditChangeNote
		}
		note, err := workflow.CheckNote(note)
		if err != nil {
			return "", "", err
		}
		fromBuiltin := rd.req.Kind == workflow.AuditBuiltin
		res, err := s.installSnapshotAs(ctx, id, *rd.proposal, note, rd.propHash, fromBuiltin)
		if err != nil {
			return "", "", err
		}
		summary = installSummary(res)
		if !res.NoOp {
			offer = id // the installed version has no score of its own yet
		}
	}
	rec := workflow.NewAuditRecord(id, rd.req.Kind, s.now().UTC().Format(time.RFC3339), rd.refHash, rd.report)
	rec.Unreviewed = opts.Auto
	if prev, ok, err := s.audits.ReadAudit(id); err == nil && ok {
		total := prev.Total
		rec.Previous = &total
	}
	if err := s.audits.WriteAudit(rec); err != nil {
		return "", "", fmt.Errorf("the edit was installed but the audit record could not be stored (approve again to retry): %w", err)
	}
	line := fmt.Sprintf("%s audited: %d (%s)", workflow.SafeText(id), rec.Total, workflow.Band(rec.Total))
	if rec.Previous != nil {
		line = fmt.Sprintf("%s %s: %d → %d (%s)", workflow.SafeText(id), map[bool]string{true: "re-scored", false: "audited"}[opts.Auto], *rec.Previous, rec.Total, workflow.Band(rec.Total))
	} else if opts.Auto {
		line = fmt.Sprintf("%s re-scored: %d (%s)", workflow.SafeText(id), rec.Total, workflow.Band(rec.Total))
	}
	if summary == "" {
		return line + " · record stored, nothing installed", "", nil
	}
	return line + " · " + summary, offer, nil
}
