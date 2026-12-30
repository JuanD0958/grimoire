package workflow

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// CreatorID is the reserved id of the protected workflow creator (ADR-0016).
const CreatorID = "workflow-creator"

// AuditorID is the reserved id of the protected workflow auditor (ADR-0019).
const AuditorID = "workflow-auditor"

// ErrProtected is returned (wrapped) when an operation would edit, copy,
// override or replace a protected workflow.
var ErrProtected = errors.New("is a protected workflow")

// ProtectedIDs lists the ids of the protected workflows (ADR-0016). They are
// loaded from embedded assets and never from a user or repo folder.
func ProtectedIDs() []string { return []string{CreatorID, AuditorID} }

// IsProtected reports whether id names a protected workflow.
func IsProtected(id string) bool { return slices.Contains(ProtectedIDs(), id) }

// ProtectedError is the error for an operation on protected workflow id; it
// wraps ErrProtected.
func ProtectedError(id string) error { return fmt.Errorf("workflow %q %w", id, ErrProtected) }

// CheckNewID reports why id can't name a new custom workflow: it must be
// lowercase kebab-case, must not start with "_", and must not be the id of
// a built-in (builtinIDs, supplied by the caller) or a protected workflow.
func CheckNewID(id string, builtinIDs []string) error {
	switch {
	case id == "":
		return fmt.Errorf("workflow id is empty")
	case strings.HasPrefix(id, "_"):
		return fmt.Errorf("workflow id %q may not start with _", id)
	case !idPattern.MatchString(id):
		return fmt.Errorf("workflow id %q must be lowercase kebab-case (a-z, 0-9, -, starting with a letter)", id)
	case IsProtected(id):
		return fmt.Errorf("workflow id %q is reserved", id)
	case slices.Contains(builtinIDs, id):
		return fmt.Errorf("workflow id %q is a built-in workflow; choose another id", id)
	}
	return nil
}
