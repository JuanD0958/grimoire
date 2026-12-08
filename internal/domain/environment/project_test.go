package environment

import "testing"

func TestValidateExternalSpecsDir(t *testing.T) {
	ok := []string{"docs/specs", "specs", "docs/specs/", "a/./b", "docs/a/../specs"}
	bad := []string{"", "  ", "/abs/specs", "~/specs", ".", "..", "../x", "a/../../x", ".grimoire", ".grimoire/specs", "./.grimoire/x", ".GRIMOIRE/specs", ".Git/hooks", ".git", ".hidden-tool/skills", "docs/../.git", "docs/specs\nx", "docs/specs\t", "docs/\x00specs"}
	for _, d := range ok {
		if err := ValidateExternalSpecsDir(d); err != nil {
			t.Errorf("%q: unexpected error %v", d, err)
		}
	}
	for _, d := range bad {
		if err := ValidateExternalSpecsDir(d); err == nil {
			t.Errorf("%q: expected an error", d)
		}
	}
}
