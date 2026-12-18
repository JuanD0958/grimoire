package fsstore

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
)

// newTestHome is a bare home (see newBareHome): none of the install tests
// need the seeded built-in workflows.
func newTestHome(t *testing.T) *Home { return newBareHome(t) }

// newBareHome is a home with an empty workflows folder: no seeding, so tests
// that do not need the built-in workflows stay fast.
func newBareHome(t *testing.T) *Home {
	t.Helper()
	h, err := NewHome(filepath.Join(t.TempDir(), ".grimoire"), config.Defaults("rt", nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(h.WorkflowsDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	return h
}

const hash64 = "sha256:0000000000000000000000000000000000000000000000000000000000000000"

func writeIndex(t *testing.T, h *Home, id, content string) {
	t.Helper()
	p, err := h.historyPath(id, HistoryIndex)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryIndexRoundTrip(t *testing.T) {
	h := newTestHome(t)
	in := []workflow.HistoryEntry{
		{Version: "1.0.1", Date: "2026-12-17T10:00:00Z", Hash: hash64, Note: "restored from 1.0.0"},
		{Version: "1.0.0", Date: "2026-12-16T09:00:00Z", Hash: hash64, Note: "edited via workflow-creator"},
	}
	b, err := encodeIndex(in)
	if err != nil {
		t.Fatal(err)
	}
	writeIndex(t, h, "hot", string(b))
	got, exists, err := h.readIndex("hot")
	if err != nil || !exists {
		t.Fatalf("read: %v exists=%v", err, exists)
	}
	if len(got) != 2 || got[0] != in[0] || got[1] != in[1] {
		t.Errorf("round trip: %+v", got)
	}
}

func TestHistoryIndexMissing(t *testing.T) {
	h := newTestHome(t)
	got, exists, err := h.readIndex("none")
	if err != nil || exists || got != nil {
		t.Errorf("missing index: %v %v %v", got, exists, err)
	}
}

func TestHistoryIndexInvalid(t *testing.T) {
	h := newTestHome(t)
	for name, content := range map[string]string{
		"corrupt yaml":  "versions: [\n",
		"empty list":    "versions: []\n",
		"missing field": "versions:\n  - version: 1.0.0\n    date: 2026-12-17T10:00:00Z\n    hash: " + hash64 + "\n",
		"unknown field": "versions:\n  - {version: 1.0.0, date: 2026-12-17T10:00:00Z, hash: " + hash64 + ", note: x, extra: 1}\n",
		"bad hash":      "versions:\n  - {version: 1.0.0, date: 2026-12-17T10:00:00Z, hash: nope, note: x}\n",
		"bad version":   "versions:\n  - {version: ../x, date: 2026-12-17T10:00:00Z, hash: " + hash64 + ", note: x}\n",
		"top level":     "other: 1\n",
	} {
		writeIndex(t, h, "bad", content)
		if _, _, err := h.readIndex("bad"); !errors.Is(err, ErrBadHistory) {
			t.Errorf("%s: want ErrBadHistory, got %v", name, err)
		}
	}
}

func TestEncodeIndexRejectsInvalid(t *testing.T) {
	if _, err := encodeIndex(nil); !errors.Is(err, ErrBadHistory) {
		t.Errorf("empty index must not encode: %v", err)
	}
	long := workflow.HistoryEntry{Version: "1.0.0", Date: "2026-12-17T10:00:00Z", Hash: hash64, Note: strings.Repeat("a", 201)}
	if _, err := encodeIndex([]workflow.HistoryEntry{long}); !errors.Is(err, ErrBadHistory) {
		t.Errorf("long note must not encode: %v", err)
	}
}

func TestHistoryPathConfined(t *testing.T) {
	h := newTestHome(t)
	if _, err := h.historyPath("../escape", HistoryIndex); err == nil {
		t.Error("id with .. must be rejected")
	}
	if _, _, err := h.readIndex("../escape"); err == nil {
		t.Error("readIndex must be confined")
	}
}
