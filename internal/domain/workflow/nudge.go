package workflow

// ArchiveStageID is the id of the optional stage that merges a task's approved
// requirements into the living specs (ADR-0015).
const ArchiveStageID = "archive"

// ArchiveNudge returns the reminder shown when a task's spec was approved but
// the living specs were not updated: the archive stage is pending or skipped.
// It never blocks anything. On the Plan tab (atFinish=false) the reminder
// appears once review is finished; in the finish dialog (atFinish=true) it
// appears whatever the review state. Workflows without an archive or spec
// stage never nudge.
func ArchiveNudge(e Effective, t TaskState, atFinish bool) (string, bool) {
	if _, ok := e.Stage(ArchiveStageID); !ok {
		return "", false
	}
	if _, ok := e.Stage("spec"); !ok {
		return "", false
	}
	if t.State("spec").State != Approved {
		return "", false
	}
	if !atFinish {
		if _, ok := e.Stage("review"); ok {
			switch t.State("review").State {
			case Done, Approved, Skipped:
			default:
				return "", false
			}
		}
	}
	switch t.State(ArchiveStageID).State {
	case Pending:
		return "Living specs not updated (archive pending)", true
	case Skipped:
		return "Living specs not updated (archive skipped)", true
	}
	return "", false
}
