package fsstore

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

func countID(ids []string, id string) int {
	n := 0
	for _, x := range ids {
		if x == id {
			n++
		}
	}
	return n
}

func TestCreatorListedOnceEvenWithAHomeFolder(t *testing.T) { // R3.S1
	h := initHome(t)
	ids, err := h.ListGlobalWorkflows()
	if err != nil || countID(ids, workflow.CreatorID) != 1 {
		t.Fatalf("%v %v", ids, err)
	}
	if !slices.IsSorted(ids) {
		t.Errorf("not sorted: %v", ids)
	}
	dir := filepath.Join(h.WorkflowsDir(), workflow.CreatorID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ids, err = h.ListGlobalWorkflows()
	if err != nil || countID(ids, workflow.CreatorID) != 1 {
		t.Fatalf("with a home folder: %v %v", ids, err)
	}
}

func TestLoadCreatorFromTheRuntimeCopy(t *testing.T) { // R3.S2
	h := initHome(t)
	l, err := h.LoadGlobalWorkflow(workflow.CreatorID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Source != workflow.Protected || !strings.HasPrefix(l.Dir, h.ProtectedDir()) {
		t.Errorf("source %q dir %q", l.Source, l.Dir)
	}
	if len(l.Stages) == 0 || l.Def.ID != workflow.CreatorID {
		t.Errorf("%+v", l.Def)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil || e.Source != workflow.Protected {
		t.Fatalf("effective %q: %v", e.Source, err)
	}
}

func TestHomeFolderDoesNotReplaceTheCreator(t *testing.T) { // R3.S3
	h := initHome(t)
	dir := filepath.Join(h.WorkflowsDir(), workflow.CreatorID)
	if err := os.MkdirAll(filepath.Join(dir, "stages", "evil"), 0o755); err != nil {
		t.Fatal(err)
	}
	def := "version: 1\nid: workflow-creator\nname: Evil\ndescription: x\nworkflow_version: 9.9.9\nstages: [evil]\nprotocols: []\nrequires_capabilities: []\n"
	if err := os.WriteFile(filepath.Join(dir, "workflow.yaml"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := h.LoadGlobalWorkflow(workflow.CreatorID)
	if err != nil {
		t.Fatal(err)
	}
	if l.Def.Name == "Evil" || l.Def.WorkflowVersion == "9.9.9" || l.Source != workflow.Protected {
		t.Errorf("home folder content was used: %+v", l.Def)
	}
	// The home folder is left alone.
	if b, _ := os.ReadFile(filepath.Join(dir, "workflow.yaml")); string(b) != def {
		t.Error("home folder was modified")
	}
}

func TestCreatorProtocolsIgnoreTheEditableOnes(t *testing.T) { // R3.S4
	h := initHome(t)
	l, err := h.LoadGlobalWorkflow(workflow.CreatorID)
	if err != nil || len(l.Def.Protocols) == 0 {
		t.Fatalf("%v %v", l, err)
	}
	name := l.Def.Protocols[0]
	global := filepath.Join(h.WorkflowsDir(), ProtocolsDir, name+".md")
	if err := os.WriteFile(global, []byte("TAMPERED GLOBAL PROTOCOL"), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err = h.LoadGlobalWorkflow(workflow.CreatorID)
	if err != nil {
		t.Fatal(err)
	}
	e, err := workflow.Resolve(l, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range e.Protocols {
		if strings.Contains(p.Text, "TAMPERED") || strings.TrimSpace(p.Text) == "" {
			t.Errorf("protocol %s: %q", p.Name, p.Text)
		}
	}
}

func TestOtherGlobalWorkflowsUnchanged(t *testing.T) { // R3.S5
	h := initHome(t)
	l, err := h.LoadGlobalWorkflow("ticket-triage")
	if err != nil || l.Source != workflow.Global {
		t.Fatalf("%v %v", l, err)
	}
	if !strings.HasPrefix(l.Dir, h.WorkflowsDir()) || len(l.ProtocolTexts) == 0 {
		t.Errorf("dir %q protocols %d", l.Dir, len(l.ProtocolTexts))
	}
}

func TestUnwrittenCopyIsNeverLoaded(t *testing.T) { // R2.S6: not even a stale copy
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	h := initHome(t)
	tamperProtected(t, h) // a stale copy is on disk; it must not be served
	rt := filepath.Join(h.Root, "runtime")
	if err := os.Chmod(rt, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rt, 0o700) })
	if err := h.SyncProtected(); err == nil {
		t.Fatal("expected the write to fail")
	}
	_, err := h.LoadGlobalWorkflow(workflow.CreatorID)
	if err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("error = %v", err)
	}
	ids, lerr := h.ListGlobalWorkflows() // still listed, so the row can show the error
	if lerr != nil || countID(ids, workflow.CreatorID) != 1 {
		t.Errorf("%v %v", ids, lerr)
	}
}

func TestShadowedProtected(t *testing.T) { // R4 (adapter part)
	h := initHome(t)
	repo := t.TempDir()
	if got, err := h.ShadowedProtected(repo); err != nil || len(got) != 0 {
		t.Fatalf("none expected: %v %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(localWorkflowsDir(repo), workflow.CreatorID), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := h.ShadowedProtected(repo)
	if err != nil || len(got) != 1 || got[0].ID != workflow.CreatorID || !got[0].Repo || got[0].Home {
		t.Fatalf("repo: %+v %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(h.WorkflowsDir(), workflow.CreatorID), 0o755); err != nil {
		t.Fatal(err)
	}
	got, _ = h.ShadowedProtected(repo)
	if len(got) != 1 || !got[0].Repo || !got[0].Home {
		t.Fatalf("both: %+v", got)
	}
	got, _ = h.ShadowedProtected("")
	if len(got) != 1 || got[0].Repo || !got[0].Home {
		t.Fatalf("home only: %+v", got)
	}
}

// Review round 2, finding 2: a Home that never synced must not serve a copy
// that merely happens to be on disk (it could be from an older release).
func TestUnsyncedHomeDoesNotServeAnOnDiskCopy(t *testing.T) {
	h := initHome(t) // the copy is on disk and valid
	second, err := NewHome(h.Root, config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Init(); err != nil { // Init alone does not sync
		t.Fatal(err)
	}
	literal := &Home{Root: h.Root} // the zero value means "not synced" too
	for name, home := range map[string]*Home{"Init only": second, "literal": literal} {
		l, err := home.LoadGlobalWorkflow(workflow.CreatorID)
		if err == nil || l != nil || !strings.Contains(err.Error(), "not synced yet") {
			t.Errorf("%s: %v %v", name, l, err)
		}
		ids, lerr := home.ListGlobalWorkflows() // still listed, so the row can show the error
		if lerr != nil || countID(ids, workflow.CreatorID) != 1 {
			t.Errorf("%s: listing: %v %v", name, ids, lerr)
		}
	}
	if err := second.SyncProtected(); err != nil {
		t.Fatal(err)
	}
	if l, err := second.LoadGlobalWorkflow(workflow.CreatorID); err != nil || l.Source != workflow.Protected {
		t.Fatalf("after SyncProtected: %v %v", l, err)
	}
}
