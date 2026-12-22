package tui_test

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func protocolsUpdate() ports.BuiltinStatus {
	return ports.BuiltinStatus{ID: "_protocols", State: ports.BuiltinOutdated, Changed: []string{"checkpoints.md"}}
}

// openWorkflowsTab opens the tab and waits for the first row plus want. The
// output streams only changed cells, so what a test needs from the first frame
// must be asked for here.
func openWorkflowsTab(t *testing.T, wf *fakeWorkflows, want ...string) *teatest.TestModel {
	t.Helper()
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, append([]string{"bug-fix"}, want...)...)
	return tm
}

// R3.S1: U on a row with its own update opens that update, whatever else is pending.
func TestUpdateKeyOpensTheRowsOwnUpdate(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.updates = []ports.BuiltinStatus{
		{ID: "bug-fix", State: ports.BuiltinOutdated, Changed: []string{"stages/a.md"}},
		protocolsUpdate(),
	}
	tm := openWorkflowsTab(t, wf, "U update")
	tm.Type("U")
	waitAll(t, tm, "Update built-in bug-fix?")
	_ = finalFrame(t, tm)
}

// R3.S2, R4.S6: a row without its own update gets the notice, not the shared
// protocols modal, and its hint does not offer U.
func TestUpdateKeyIgnoredOnRowWithoutUpdate(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.updates = []ports.BuiltinStatus{protocolsUpdate()}
	tm := openWorkflowsTab(t, wf, "shared protocols", "o override")
	tm.Type("U")
	waitAll(t, tm, "No built-in update for this workflow")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "Update built-in") {
		t.Fatalf("the protocols update opened from a workflow row:\n%s", frame)
	}
	if strings.Contains(frame, "U update") {
		t.Fatalf("U offered on a row without an update:\n%s", frame)
	}
}

// R3.S3, R3.S4, R3.S5, R3.S7: the shared protocols are a selectable row.
func TestSharedProtocolsRow(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.updates = []ports.BuiltinStatus{protocolsUpdate()}
	tm := openWorkflowsTab(t, wf, "shared protocols")
	tm.Type("jjj") // bug-fix, software-development, workflow-creator, then the protocols row
	waitAll(t, tm, "Instructions shared by every workflow", "checkpoints.md", "U update shared protocols")
	tm.Type("o") // no override of the shared protocols
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	tm.Type("e")
	waitAll(t, tm, "shared protocols are updated with U, not edited")
	wf.mu.Lock()
	if len(wf.scaffolded) != 0 {
		t.Errorf("scaffolded %v", wf.scaffolded)
	}
	wf.mu.Unlock()
	tm.Type("U")
	waitAll(t, tm, "Update built-in _protocols?")
	tm.Type("y")
	waitAll(t, tm, "Updated _protocols")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "shared protocols") {
		t.Fatalf("the protocols row stayed after its update:\n%s", frame)
	}
	if !strings.Contains(frame, "Software Development") {
		t.Fatalf("the selection fell on no workflow:\n%s", frame)
	}
}

// R3.S3: j wraps from the protocols row to the first workflow.
func TestSharedProtocolsRowWraps(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.updates = []ports.BuiltinStatus{protocolsUpdate()}
	tm := openWorkflowsTab(t, wf, "shared protocols")
	tm.Type("jjjj")
	if frame := finalFrame(t, tm); !strings.Contains(frame, "o override for this repo") || strings.Contains(frame, "U update shared protocols") {
		t.Fatalf("j did not wrap to the first workflow:\n%s", frame)
	}
	tm2 := openWorkflowsTab(t, wf, "shared protocols")
	tm2.Type("k") // from the first row back to the protocols row
	waitAll(t, tm2, "U update shared protocols")
	_ = finalFrame(t, tm2)
}

// R4.S5: o is offered only on a global row; neither a repo definition nor an
// override has anything left to scaffold.
func TestOverrideHintOnlyWhereItWorks(t *testing.T) {
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{
		{ID: "bug-fix", Name: "Bug fix", Source: workflow.Global},
		{ID: "overridden", Name: "Overridden", Source: workflow.Local, Overridden: true},
		{ID: "repo-only", Name: "Repo only", Source: workflow.Local},
	}
	tm := openWorkflowsTab(t, wf, "o override")
	tm.Type("j")
	waitAll(t, tm, "local") // the pane resolved the selected row
	if frame := finalFrame(t, tm); strings.Contains(frame, "o override") {
		t.Fatalf("o offered on an overridden row:\n%s", frame)
	}

	tm2 := openWorkflowsTab(t, wf, "o override")
	tm2.Type("jj")
	waitAll(t, tm2, "local")
	if frame := finalFrame(t, tm2); strings.Contains(frame, "o override") {
		t.Fatalf("o offered on a repo-only row:\n%s", frame)
	}
}

const overrideBugFix = "/code/esm-api/.grimoire/workflows/bug-fix/workflow.yaml"

// R1.S1, R2.S1, R2.S2: after o the row shows the override at once, stays
// selected, and the notice and the pane say where the file is.
func TestOverrideRefreshesTheTab(t *testing.T) {
	wf := protectedWorkflowsFake()
	tm := openWorkflowsTab(t, wf, "o override")
	tm.Type("o")
	waitAll(t, tm, "Created "+overrideBugFix, "override: "+overrideBugFix)
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "reopen") {
		t.Errorf("the notice still tells the user to reopen the tab:\n%s", frame)
	}
	var row string
	for _, line := range strings.Split(frame, "\n") {
		if i := strings.Index(line, "bug-fix "); i >= 0 {
			row, _, _ = strings.Cut(line[i:], "│")
			break
		}
	}
	if !strings.Contains(row, "override") {
		t.Errorf("the bug-fix row has no override tag: %q\n%s", row, frame)
	}
	if strings.Contains(frame, "o override") {
		t.Errorf("o is still offered on the overridden row:\n%s", frame)
	}
}

// R1.S2: the selection follows the workflow id when the reloaded list is ordered differently.
func TestOverrideKeepsSelectionById(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.reverseAfter = true // after the override the list is workflow-creator, software-development, bug-fix
	tm := openWorkflowsTab(t, wf, "o override")
	tm.Type("o")
	waitAll(t, tm, "override: "+overrideBugFix)
	frame := finalFrame(t, tm)
	for _, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "▌") && strings.Contains(line, "bug-fix") {
			return
		}
	}
	t.Fatalf("bug-fix is not the selected row after the reload:\n%s", frame)
}

// R1.S3, R2.S3: a failed scaffold shows its error and leaves the list alone.
func TestOverrideFailureKeepsTheList(t *testing.T) {
	wf := protectedWorkflowsFake()
	wf.scaffoldErr = errors.New("boom: already exists")
	tm := openWorkflowsTab(t, wf, "o override")
	tm.Type("o")
	waitAll(t, tm, "boom: already exists")
	frame := finalFrame(t, tm)
	if strings.Contains(frame, "override: /") || strings.Contains(frame, "Created") {
		t.Errorf("a failed override looks done:\n%s", frame)
	}
	if !strings.Contains(frame, "o override") {
		t.Errorf("o is no longer offered after a failure:\n%s", frame)
	}
}

// The pane of the shared-protocols row says when the copy has local edits and
// cuts a long list of changed files instead of overflowing.
func TestSharedProtocolsDetailEditedAndTruncated(t *testing.T) {
	wf := protectedWorkflowsFake()
	var files []string
	for i := 0; i < 60; i++ {
		files = append(files, fmt.Sprintf("protocol-%02d.md", i))
	}
	wf.updates = []ports.BuiltinStatus{{ID: "_protocols", State: ports.BuiltinModified, Changed: files}}
	tm := openWorkflowsTab(t, wf, "shared protocols")
	tm.Type("jjj")
	frame := finalFrame(t, tm)
	for _, want := range []string{"Your copy has local edits", "protocol-00.md", "U update shared protocols"} {
		if !strings.Contains(frame, want) {
			t.Errorf("the protocols pane lacks %q:\n%s", want, frame)
		}
	}
	if !regexp.MustCompile(`… \d+ more`).MatchString(frame) || strings.Contains(frame, "protocol-59.md") {
		t.Errorf("the changed files were not cut:\n%s", frame)
	}
	assertFrame(t, frame, 160, 44)
}

// R2.S4: a path longer than the pane wraps over several lines, never truncated.
func TestOverridePathWrapsInThePane(t *testing.T) {
	const id = "a-very-long-workflow-identifier-that-forces-the-override-path-to-wrap"
	wf := newFakeWorkflows()
	wf.list = []workflows.Summary{{ID: id, Name: "Long", Source: workflow.Global}}
	tm := teatest.NewTestModel(t, newModelWF(registered(), newFakeSessions(), newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(100, 30))
	waitAll(t, tm, "esm-api")
	tm.Type("3")
	waitAll(t, tm, "a-very-long")
	tm.Type("o")
	waitAll(t, tm, "override: /code")
	frame := finalFrame(t, tm)
	var pane strings.Builder
	for _, line := range strings.Split(frame, "\n") {
		if _, right, ok := strings.Cut(line, "││"); ok {
			pane.WriteString(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(right), "│")))
		}
	}
	want := "override: /code/esm-api/.grimoire/workflows/" + id + "/workflow.yaml"
	if !strings.Contains(pane.String(), want) {
		t.Errorf("the pane does not hold the whole path %q:\n%s", want, frame)
	}
}

// R1.S5: a successful override also refreshes the Plan data of the selected task.
func TestOverrideAlsoRefreshesThePlan(t *testing.T) {
	fs := newFakeSessions()
	wf := protectedWorkflowsFake()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(160, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj") // the task row: the Plan tab follows it
	tm.Type("3")
	waitFor(t, tm, "bug-fix")
	calls := func() int {
		wf.mu.Lock()
		defer wf.mu.Unlock()
		return wf.forTaskCalls
	}
	// Let the loads started by the navigation settle.
	for prev, same := -1, 0; same < 3; time.Sleep(100 * time.Millisecond) {
		if c := calls(); c == prev {
			same++
		} else {
			prev, same = c, 0
		}
	}
	before := calls()
	tm.Type("o")
	waitFor(t, tm, "Created ")
	deadline := time.Now().Add(3 * time.Second)
	for calls() == before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if calls() == before {
		t.Errorf("ForTask was not called after the override")
	}
	_ = finalFrame(t, tm)
}
