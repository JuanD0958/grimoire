package workflow

import (
	"fmt"
	"slices"
	"strings"
)

// CreatorID is the reserved id of the protected workflow creator (ADR-0016).
const CreatorID = "workflow-creator"

// CheckNewID reports why id can't name a new custom workflow: it must be
// lowercase kebab-case, must not start with "_", and must not be the id of
// a built-in (builtinIDs, supplied by the caller) or the reserved creator.
func CheckNewID(id string, builtinIDs []string) error {
	switch {
	case id == "":
		return fmt.Errorf("workflow id is empty")
	case strings.HasPrefix(id, "_"):
		return fmt.Errorf("workflow id %q may not start with _", id)
	case !idPattern.MatchString(id):
		return fmt.Errorf("workflow id %q must be lowercase kebab-case (a-z, 0-9, -, starting with a letter)", id)
	case id == CreatorID:
		return fmt.Errorf("workflow id %q is reserved", id)
	case slices.Contains(builtinIDs, id):
		return fmt.Errorf("workflow id %q is a built-in workflow; choose another id", id)
	}
	return nil
}
