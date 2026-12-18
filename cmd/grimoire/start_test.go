package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// newStartHome returns a home that has run Init, as runTUI does before
// startUnderLock.
func newStartHome(t *testing.T, root string) *fsstore.Home {
	t.Helper()
	h, err := fsstore.NewHome(root, config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Init(); err != nil {
		t.Fatal(err)
	}
	return h
}

func creatorFile(h *fsstore.Home) string {
	return filepath.Join(h.ProtectedDir(), workflow.CreatorID, "workflow.yaml")
}

// The protected workflow loads after a normal start (review round 2, finding 1:
// without this call in the start sequence the product has no creator at all).
func TestStartUnderLockMakesTheCreatorLoad(t *testing.T) {
	h := newStartHome(t, filepath.Join(t.TempDir(), "home"))
	if _, err := h.LoadGlobalWorkflow(workflow.CreatorID); err == nil {
		t.Fatal("the creator loaded before the start step ran: Init must not sync")
	}
	lock, syncErr, err := startUnderLock(h)
	if err != nil || syncErr != nil {
		t.Fatalf("err %v, syncErr %v", err, syncErr)
	}
	defer func() { _ = lock.Release() }()
	l, err := h.LoadGlobalWorkflow(workflow.CreatorID)
	if err != nil || l.Source != workflow.Protected {
		t.Fatalf("%v %v", l, err)
	}
}

// The order is the point: a second launch that the lock refuses must not touch
// the copy the first one is reading (round 1, finding 1).
func TestRefusedSecondLaunchDoesNotSyncTheCopy(t *testing.T) {
	root := filepath.Join(t.TempDir(), "home")
	first := newStartHome(t, root)
	lock, syncErr, err := startUnderLock(first)
	if err != nil || syncErr != nil {
		t.Fatalf("%v %v", err, syncErr)
	}
	defer func() { _ = lock.Release() }()

	// The running instance's copy is edited, so a sync would visibly repair it.
	if err := os.WriteFile(creatorFile(first), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(creatorFile(first))
	if err != nil {
		t.Fatal(err)
	}

	second := newStartHome(t, root) // runTUI runs Init before it takes the lock
	l2, syncErr2, err := startUnderLock(second)
	var locked fsstore.ErrLocked
	if !errors.As(err, &locked) || l2 != nil || syncErr2 != nil {
		t.Fatalf("second launch: lock %v, syncErr %v, err %v", l2, syncErr2, err)
	}
	after, err := os.Stat(creatorFile(first))
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("the copy was replaced by a launch the lock refused: %v", err)
	}
	if b, _ := os.ReadFile(creatorFile(first)); string(b) != "tampered" {
		t.Error("the refused launch repaired the copy")
	}
}

// A sync failure must not stop start (spec R2.S6): the lock is held, no error
// is returned, and the creator reports why it is unavailable.
func TestStartUnderLockGoesOnWhenTheCopyCannotBeWritten(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	h := newStartHome(t, filepath.Join(t.TempDir(), "home"))
	lock, _, err := startUnderLock(h) // first start: creates the copy and the lock file
	if err != nil {
		t.Fatal(err)
	}
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(creatorFile(h), []byte("tampered"), 0o644); err != nil { // so a rewrite is needed
		t.Fatal(err)
	}
	rt := filepath.Join(h.Root, "runtime")
	if err := os.Chmod(rt, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rt, 0o700) })

	lock, syncErr, err := startUnderLock(h)
	if err != nil {
		t.Fatalf("start must not fail on a sync error: %v", err)
	}
	defer func() { _ = lock.Release() }()
	if syncErr == nil {
		t.Fatal("the sync error was not returned for the caller to log")
	}
	if _, err := h.LoadGlobalWorkflow(workflow.CreatorID); err == nil || !strings.Contains(err.Error(), "unavailable") {
		t.Fatalf("the creator must report it is unavailable: %v", err)
	}
}
