package workflow

import (
	"os"
	"regexp"
	"slices"
	"sort"
	"testing"
)

// LintRules must list exactly the rule ids the lint code can report, so the
// workflow creator's instructions (which must name each rule) cannot drift
// from the linter (GRIMOIRE-53 R7.S2, R7.S3).
func TestLintRulesMatchTheLintCode(t *testing.T) {
	sources := []string{
		"lint.go", "lint_rules.go", "lint_secret.go",
		"../../adapters/fsstore/lint.go",
	}
	re := regexp.MustCompile(`(?:errFinding|warnFinding|errf|warnf|brokenLink)\("([a-z-]+)"|Rule:\s*"([a-z-]+)"`)
	found := map[string]bool{}
	for _, src := range sources {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			id := m[1] + m[2]
			found[id] = true
		}
	}
	var want []string
	for id := range found {
		want = append(want, id)
	}
	sort.Strings(want)
	if !slices.Equal(want, LintRules) {
		for _, id := range want {
			if !slices.Contains(LintRules, id) {
				t.Errorf("rule %q is used in the lint code but missing from LintRules: add it, and name it in the workflow creator's draft instructions", id)
			}
		}
		for _, id := range LintRules {
			if !found[id] {
				t.Errorf("rule %q is in LintRules but not used in the lint code", id)
			}
		}
	}
	if !sort.StringsAreSorted(LintRules) {
		t.Error("LintRules must be sorted")
	}
}
