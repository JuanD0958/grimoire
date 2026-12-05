package github

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/ports"
)

const prList = `[{"number":42,"url":"https://github.com/acme/api/pull/42","title":"Add retry","state":"OPEN","isDraft":false,
"reviewDecision":"CHANGES_REQUESTED","statusCheckRollup":[
 {"__typename":"CheckRun","name":"test","status":"COMPLETED","conclusion":"SUCCESS"},
 {"__typename":"CheckRun","name":"lint","status":"COMPLETED","conclusion":"FAILURE"},
 {"__typename":"CheckRun","name":"e2e","status":"IN_PROGRESS","conclusion":""},
 {"__typename":"CheckRun","name":"docs","status":"COMPLETED","conclusion":"SKIPPED"},
 {"__typename":"StatusContext","context":"ci/legacy","state":"SUCCESS"}]}]`

const threads = `{"data":{"repository":{"pullRequest":{"reviewThreads":{"nodes":[{"isResolved":true},{"isResolved":false},{"isResolved":false}]}}}}}`

func TestPullRequestFor(t *testing.T) {
	var calls [][]string
	c := &CLI{Run: func(_ context.Context, dir string, args ...string) ([]byte, error) {
		calls = append(calls, args)
		switch args[0] {
		case "pr":
			return []byte(prList), nil
		case "api":
			return []byte(threads), nil
		}
		return nil, errors.New("unexpected")
	}}
	pr, err := c.PullRequestFor(context.Background(), "/repo", "feat/esm-1-x")
	if err != nil || pr == nil {
		t.Fatalf("%v %v", pr, err)
	}
	if pr.Number != 42 || pr.ReviewDecision != "CHANGES_REQUESTED" || pr.UnresolvedThreads != 2 || len(pr.Checks) != 5 {
		t.Errorf("%+v", pr)
	}
	want := []ports.CheckState{ports.CheckPass, ports.CheckFail, ports.CheckPending, ports.CheckSkipped, ports.CheckPass}
	for i, ch := range pr.Checks {
		if ch.State != want[i] {
			t.Errorf("%s: %s want %s", ch.Name, ch.State, want[i])
		}
	}
	if pr.Checks[4].Name != "ci/legacy" {
		t.Errorf("status context name %q", pr.Checks[4].Name)
	}
	if got := strings.Join(calls[0], " "); !strings.Contains(got, "--head feat/esm-1-x") {
		t.Errorf("list args %q", got)
	}
	if got := strings.Join(calls[1], " "); !strings.Contains(got, "owner=acme") || !strings.Contains(got, "name=api") || !strings.Contains(got, "number=42") {
		t.Errorf("graphql args %q", got)
	}
}

func TestNoPRAndErrors(t *testing.T) {
	c := &CLI{Run: func(context.Context, string, ...string) ([]byte, error) { return []byte("[]"), nil }}
	if pr, err := c.PullRequestFor(context.Background(), "/r", "b"); pr != nil || err != nil {
		t.Errorf("%v %v", pr, err)
	}
	for stderr, want := range map[string]error{
		"To get started with GitHub CLI, please run:  gh auth login": ports.ErrCodeHostCLI,
		"no git remotes found": ports.ErrNoCodeHostRemote,
		"none of the git remotes configured for this repository point to a known GitHub host": ports.ErrNoCodeHostRemote,
	} {
		if err := classify(stderr, errors.New("exit 1")); !errors.Is(err, want) {
			t.Errorf("%q → %v", stderr, err)
		}
	}
	// Threads failing doesn't fail the PR: the count is just unknown.
	c = &CLI{Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "api" {
			return nil, errors.New("rate limited")
		}
		return []byte(prList), nil
	}}
	if pr, err := c.PullRequestFor(context.Background(), "/r", "b"); err != nil || pr.UnresolvedThreads != -1 {
		t.Errorf("%+v %v", pr, err)
	}
}
