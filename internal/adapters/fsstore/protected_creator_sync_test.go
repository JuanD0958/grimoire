package fsstore

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/schemas"
)

// schemaFields returns the top-level property names of a schema file.
func schemaFields(t *testing.T, file string) []string {
	t.Helper()
	b, err := schemas.FS.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	var out []string
	for k := range s.Properties {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// The creator's draft instructions carry the file-format rules, so they must
// name every field a draft may use, every lint rule and the draft limits
// (spec R7).
func TestCreatorDraftTextMatchesSchemasAndLinter(t *testing.T) {
	text := creatorStageText(t, "draft")

	// R7.S1: every stage.yaml field, and every workflow.yaml field except the
	// ones a draft may not contain.
	notInDrafts := []string{"extends", "overrides"}
	var fields []string
	fields = append(fields, schemaFields(t, "stage.schema.json")...)
	for _, f := range schemaFields(t, "workflow.schema.json") {
		if !slices.Contains(notInDrafts, f) {
			fields = append(fields, f)
		}
	}
	for _, f := range fields {
		if !strings.Contains(text, "`"+f+"`") {
			t.Errorf("draft instructions do not name the field `%s`; add it to the File format section", f)
		}
	}
	for _, f := range notInDrafts {
		if !strings.Contains(text, "no `"+f+"`") {
			t.Errorf("draft instructions must say a draft has no `%s`", f)
		}
	}

	// R7.S2, R7.S3: every lint rule the linter can report.
	for _, id := range workflow.LintRuleIDs() {
		if !strings.Contains(text, "`"+id+"`") {
			t.Errorf("draft instructions do not name the lint rule `%s`; add it to the Lint rules section", id)
		}
	}

	// R7.S4: the limits the install check enforces.
	limits := fmt.Sprintf("%d KiB per file, %d files, %d MiB in total", MaxDraftFileBytes>>10, MaxDraftFiles, MaxDraftBytes>>20)
	if !strings.Contains(text, limits) {
		t.Errorf("draft instructions must state the draft limits %q", limits)
	}
}
