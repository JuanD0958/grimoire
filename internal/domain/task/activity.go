package task

import "time"

// ActivityKind is a Grimoire action recorded in a task's activity log.
type ActivityKind string

// Activity kinds (Activity tab; hook events come from the runtime instead).
const (
	ActTaskCreated     ActivityKind = "task-created"
	ActSessionStarted  ActivityKind = "session-started"
	ActSessionResumed  ActivityKind = "session-resumed"
	ActSessionEnded    ActivityKind = "session-ended"
	ActStageChanged    ActivityKind = "stage"
	ActApproved        ActivityKind = "approved"
	ActRejected        ActivityKind = "rejected"
	ActSkipped         ActivityKind = "skipped"
	ActWorkflowAdopted ActivityKind = "workflow-adopted"
	ActFinished        ActivityKind = "finished"
	ActWorktreeRemoved ActivityKind = "worktree-removed"
	ActBranchDeleted   ActivityKind = "branch-deleted"
)

// ActivityEntry is one line of tasks/<KEY>/activity.jsonl.
type ActivityEntry struct {
	At     time.Time    `json:"at"`
	Kind   ActivityKind `json:"kind"`
	Detail string       `json:"detail,omitempty"`
	By     string       `json:"by,omitempty"`
}
