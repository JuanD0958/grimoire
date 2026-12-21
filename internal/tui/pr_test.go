package tui_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/ports"
)

func changesFrame(t *testing.T, fs *fakeSessions) string {
	t.Helper()
	tm := teatest.NewTestModel(t, newModelWith(registered(), fs), teatest.WithInitialTermSize(140, 44))
	waitFor(t, tm, "LOCAL-1")
	tm.Type("jj") // LOCAL-1 task row
	tm.Type("D")
	waitAll(t, tm, "Changed files (2)")
	return finalFrame(t, tm)
}

func TestPullRequestPanel(t *testing.T) {
	fs := newFakeSessions()
	fs.pr = &ports.PullRequest{Number: 42, URL: "https://github.com/acme/api/pull/42", Title: "Add retry", State: "OPEN",
		ReviewDecision: "CHANGES_REQUESTED", UnresolvedThreads: 2,
		Checks: []ports.Check{{Name: "test", State: ports.CheckPass}, {Name: "lint", State: ports.CheckFail}, {Name: "e2e", State: ports.CheckPending}}}
	frame := changesFrame(t, fs)
	for _, want := range []string{"PR #42 Add retry", "open", "changes requested", "2 unresolved thread(s)",
		"✓ 1", "✕ 1", "◌ 1", "failing: lint", "github.com/acme/api/pull/42", "/grimoire:address-feedback"} {
		if !strings.Contains(frame, want) {
			t.Errorf("missing %q", want)
		}
	}
	assertFrame(t, frame, 140, 44)
}

func TestPullRequestPanelStates(t *testing.T) {
	cases := map[string]error{
		"No pull request for this branch yet": nil,
		"run `gh auth login`":                 fmt.Errorf("%w: run `gh auth login`", ports.ErrCodeHostCLI),
		"No GitHub remote":                    ports.ErrNoCodeHostRemote,
	}
	for want, err := range cases {
		fs := newFakeSessions()
		fs.prErr = err
		if frame := changesFrame(t, fs); !strings.Contains(frame, want) {
			t.Errorf("%q not shown", want)
		}
	}
}
