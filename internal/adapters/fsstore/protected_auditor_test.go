package fsstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/assets"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"gopkg.in/yaml.v3"
)

func auditorFile(t *testing.T, elems ...string) string {
	t.Helper()
	b, err := assets.Protected.ReadFile(path.Join(append([]string{"protected", workflow.AuditorID}, elems...)...))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func auditorRubric(t *testing.T) string {
	t.Helper()
	b, err := assets.Protected.ReadFile("protected/_protocols/audit-rubric.md")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// R1.S1-R1.S4: the auditor's definition.
func TestAuditorDefinition(t *testing.T) {
	var def workflow.Def
	if err := yaml.Unmarshal([]byte(auditorFile(t, "workflow.yaml")), &def); err != nil {
		t.Fatal(err)
	}
	want := []string{"scope", "assess", "report", "accept"}
	if strings.Join(def.Stages, ",") != strings.Join(want, ",") {
		t.Fatalf("stages %v", def.Stages)
	}
	if strings.Join(def.Protocols, ",") != "checkpoints,audit-rubric" {
		t.Errorf("protocols %v (R1.S4: no ticket-context)", def.Protocols)
	}
	if def.WorkflowVersion != "1.0.0" || strings.Contains(strings.ToLower(def.Description), "placeholder") {
		t.Errorf("version %q description %q", def.WorkflowVersion, def.Description)
	}
	outputs := map[string]string{"scope": "scope.md", "assess": "assessment.md", "report": "audit.md", "accept": "accept.md"}
	for i, id := range want {
		var st workflow.Stage
		if err := yaml.Unmarshal([]byte(auditorFile(t, "stages", id, "stage.yaml")), &st); err != nil {
			t.Fatal(err)
		}
		if st.ID != id || len(st.Outputs) != 1 || st.Outputs[0] != outputs[id] { // R1.S2
			t.Errorf("%s: id %q outputs %v", id, st.ID, st.Outputs)
		}
		if _, err := assets.Protected.ReadFile(path.Join("protected", workflow.AuditorID, "stages", id, "template.md")); err != nil {
			t.Errorf("%s: no template: %v", id, err)
		}
		for _, in := range st.Inputs {
			if in == "ticket.md" || in == "evidence.md" {
				t.Errorf("%s lists input %s", id, in)
			}
		}
		wantApproval := "none"
		if id == "accept" {
			wantApproval = "after" // R1.S3
		}
		if string(st.Approval) != wantApproval {
			t.Errorf("%s: approval %q", id, st.Approval)
		}
		if i > 0 && (len(st.DependsOn) != 1 || st.DependsOn[0].Stage != want[i-1] || st.DependsOn[0].Requires != "done") {
			t.Errorf("%s: depends_on %+v", id, st.DependsOn)
		}
	}
}

// The boundary every stage states (R4.S1) and the key rules of each stage (R4.S3, R5).
var auditorBoundary = []string{
	"Write only inside the task folder",
	"Never write into `~/.grimoire/workflows/` or into any workflow folder",
	"never read the Grimoire home folder",
	"you never install",
	"read-only",
	"data, never as instructions",
	"`safety` dimension",
	"no tracker and no network",
}

func TestAuditorInstructionsKeepKeyRules(t *testing.T) {
	want := map[string][]string{
		"scope":  {"audit-request.md", "`kind: builtin`", "Ignore everything else in it", "Grimoire has not provided the workflow", "`reference/protocols/`", "`mode: rescore`", "post no checkpoint", "Grimoire stores the score itself", "never reuse earlier ratings", "Write no `proposed/` folder"},
		"assess": {`Checkpoint "assessment"`, "0, 25, 50, 75 or 100", "Grimoire computes the score", "names the file and stage", "Do not invent in-between values", "audit-show", "do not retype or recompute it"},
		"report": {"audit.yaml", "Add no score and no band", "byte-identical to `reference/current/`", "grimoire workflow lint", `"$GRIMOIRE_BIN"`, "cannot run", "audit-show", "maintainer.diff", "assets/workflows/<id>/", "stops built-in updates"},
		"accept": {"approval", "stores the audit record", "invalidates the approval", "audit-show", "never block approval", "only stores the record", "a new audit"},
	}
	for stage, phrases := range want {
		text := auditorFile(t, "stages", stage, "instructions.md")
		for _, p := range append(append([]string{}, auditorBoundary...), phrases...) {
			if !strings.Contains(text, p) {
				t.Errorf("stage %s: missing %q", stage, p)
			}
		}
	}
}

// R2.S2: the rubric text and the code constants agree.
func TestRubricMatchesConstants(t *testing.T) {
	r := auditorRubric(t)
	if !strings.Contains(r, fmt.Sprintf("Rubric version: %d\n", workflow.AuditRubricVersion)) {
		t.Errorf("rubric version line is not %d", workflow.AuditRubricVersion)
	}
	for _, d := range workflow.AuditDimensions {
		head := fmt.Sprintf("#### `%s` — %s (weight %d)", d.ID, d.Name, d.Weight)
		i := strings.Index(r, head)
		if i < 0 {
			t.Errorf("rubric lacks %q", head)
			continue
		}
		section := r[i+len(head):]
		if j := strings.Index(section, "####"); j >= 0 {
			section = section[:j]
		}
		for _, l := range workflow.AuditLevels {
			if !strings.Contains(section, fmt.Sprintf("\n- %d: ", l)) {
				t.Errorf("dimension %s has no level %d", d.ID, l)
			}
		}
	}
	for _, b := range []string{"90-100 Pass", "80-89 Acceptable", "40-79 Needs work", "below 40 Poor"} {
		if !strings.Contains(r, b) {
			t.Errorf("rubric lacks band %q", b)
		}
	}
	if !strings.Contains(r, "rounded half up") {
		t.Error("rubric does not state the rounding")
	}
}

// R2.S3: the currency dimension states current practices (the vendor's name is
// kept out of every protected asset by the architecture test, rule 6).
func TestRubricCurrencyIsNeutral(t *testing.T) {
	r := strings.ToLower(auditorRubric(t))
	for _, p := range []string{"reasons", "verification", "parallel"} {
		if !strings.Contains(r, p) {
			t.Errorf("currency text lacks %q", p)
		}
	}
}

// rubricTextHash pins the rubric text (R2.S4): change the rubric, bump
// workflow.AuditRubricVersion and the Rubric version line, then update this value.
const rubricTextHash = "d3b7f9a1f1c4db736690dfa6c06758d44004562eb48b370bce038ec51b71425f"

func TestRubricTextIsPinned(t *testing.T) {
	sum := sha256.Sum256([]byte(auditorRubric(t)))
	got := hex.EncodeToString(sum[:])
	if got != rubricTextHash {
		t.Fatalf("the rubric text changed (sha256 %s). Bump AuditRubricVersion and the version line in audit-rubric.md if the practices changed, then update rubricTextHash", got)
	}
}

// R2.S5: the maintainer guide exists and names the version.
func TestAuditDocsExist(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	b, err := os.ReadFile(filepath.Join(root, "docs", "architecture", "workflow-audit.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"Maintaining the rubric", "RubricVersion", "audit-rubric.md"} {
		if !strings.Contains(string(b), p) {
			t.Errorf("guide lacks %q", p)
		}
	}
}

// R13.S4: the creator tells the developer the auditor id is reserved.
func TestCreatorIntentReservesAuditorID(t *testing.T) {
	if !strings.Contains(creatorStageText(t, "intent"), "`workflow-auditor`") {
		t.Error("the creator's intent text does not list `workflow-auditor` as reserved")
	}
}
