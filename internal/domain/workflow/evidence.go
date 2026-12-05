package workflow

import (
	"regexp"
	"strings"
)

// EvidenceFile is the task artifact where the agent records what it needs
// from the developer (queries to run, logs, product decisions) and the
// answers (checkpoint protocol).
const EvidenceFile = "evidence.md"

// Evidence request statuses.
const (
	EvidenceOpen     = "open"
	EvidenceAnswered = "answered"
	EvidenceDropped  = "dropped"
)

// EvidenceRequest is one "## E<n> · <status> · <title>" entry.
type EvidenceRequest struct {
	ID     string
	Status string
	Title  string
}

// Open reports whether the request still waits for the developer.
func (r EvidenceRequest) Open() bool { return r.Status == EvidenceOpen }

var evidenceHeading = regexp.MustCompile(`(?im)^##\s+(E\d+)\s*[·|:\-–—]\s*(open|answered|dropped|closed|done)\b\s*(?:[·|:\-–—]\s*(.*))?$`)

// ParseEvidence reads the requests in evidence.md. Unknown headings are
// ignored; "closed"/"done" count as answered. A later heading with the same
// id wins (the agent may rewrite the file).
func ParseEvidence(md string) []EvidenceRequest {
	var out []EvidenceRequest
	idx := map[string]int{}
	for _, m := range evidenceHeading.FindAllStringSubmatch(md, -1) {
		r := EvidenceRequest{ID: strings.ToUpper(m[1]), Status: strings.ToLower(m[2]), Title: strings.TrimSpace(m[3])}
		if r.Status == "closed" || r.Status == "done" {
			r.Status = EvidenceAnswered
		}
		if i, ok := idx[r.ID]; ok {
			out[i] = r
			continue
		}
		idx[r.ID] = len(out)
		out = append(out, r)
	}
	return out
}

// OpenEvidence filters the requests still waiting for the developer.
func OpenEvidence(rs []EvidenceRequest) []EvidenceRequest {
	var out []EvidenceRequest
	for _, r := range rs {
		if r.Open() {
			out = append(out, r)
		}
	}
	return out
}
