package workflow

import (
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
)

// LintRuleIDs must list exactly the rule ids the lint code can report, so the
// workflow creator's instructions (which must name each rule) cannot drift
// from the linter (GRIMOIRE-53 R7.S2, R7.S3). Rule ids must be string
// literals at the call site, which the test also enforces.
func TestLintRulesMatchTheLintCode(t *testing.T) {
	sources := []string{
		"lint.go", "lint_rules.go", "lint_secret.go",
		"../../adapters/fsstore/lint.go",
	}
	literal := regexp.MustCompile(`(?:errFinding|warnFinding|errf|warnf)\("([a-z-]+)"|Finding\{Rule:\s*"([a-z-]+)"`)
	anyCall := regexp.MustCompile(`(?:errFinding|warnFinding|errf|warnf)\(\s*[^"\s)]`)
	found := map[string]bool{}
	for _, src := range sources {
		b, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "func ") || strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if anyCall.MatchString(line) {
				t.Errorf("%s:%d passes a rule id that is not a string literal; the creator sync test cannot see it: %s", src, i+1, strings.TrimSpace(line))
			}
			for _, m := range literal.FindAllStringSubmatch(line, -1) {
				found[m[1]+m[2]] = true
			}
		}
	}
	var want []string
	for id := range found {
		want = append(want, id)
	}
	sort.Strings(want)
	got := LintRuleIDs()
	if !slices.Equal(want, got) {
		for _, id := range want {
			if !slices.Contains(got, id) {
				t.Errorf("rule %q is used in the lint code but missing from lintRules: add it, and name it in the workflow creator's draft instructions", id)
			}
		}
		for _, id := range got {
			if !found[id] {
				t.Errorf("rule %q is in lintRules but not used in the lint code", id)
			}
		}
	}
	if !sort.StringsAreSorted(got) {
		t.Error("lintRules must be sorted")
	}
}

func TestLintRuleIDsReturnsACopy(t *testing.T) {
	a := LintRuleIDs()
	a[0] = "changed"
	if LintRuleIDs()[0] == "changed" {
		t.Error("LintRuleIDs exposes the internal slice")
	}
}
