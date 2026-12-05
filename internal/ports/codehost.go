package ports

import (
	"context"
	"errors"
)

// Code host errors adapters wrap so the UI can explain what to do.
var (
	// ErrCodeHostCLI means the code host CLI is missing or not logged in.
	ErrCodeHostCLI = errors.New("code host CLI unavailable")
	// ErrNoCodeHostRemote means the repository has no remote on the code host.
	ErrNoCodeHostRemote = errors.New("no code host remote")
)

// CheckState is a CI check's normalized state.
type CheckState string

// Check states.
const (
	CheckPass    CheckState = "pass"
	CheckFail    CheckState = "fail"
	CheckPending CheckState = "pending"
	CheckSkipped CheckState = "skipped"
)

// Check is one CI check or status on a pull request.
type Check struct {
	Name  string
	State CheckState
}

// PullRequest is the read-only view of a branch's pull request.
type PullRequest struct {
	Number int
	URL    string
	Title  string
	State  string // OPEN, MERGED, CLOSED
	Draft  bool
	// ReviewDecision is APPROVED, CHANGES_REQUESTED, REVIEW_REQUIRED or "".
	ReviewDecision string
	Checks         []Check
	// UnresolvedThreads counts review threads not resolved yet (-1 = unknown).
	UnresolvedThreads int
}

// CodeHost reads pull request state (GitHub via `gh` in M6). Read-only.
type CodeHost interface {
	// PullRequestFor returns the most recent PR whose head is branch, or nil.
	// dir is any checkout of the repository.
	PullRequestFor(ctx context.Context, dir, branch string) (*PullRequest, error)
}
