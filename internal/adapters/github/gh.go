// Package github implements ports.CodeHost with the GitHub CLI (`gh`), which
// handles authentication itself. Read-only: it never pushes, comments or
// changes pull requests.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strconv"
	"strings"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// Runner runs gh with args in dir and returns stdout, or an error carrying
// stderr. Tests replace it.
type Runner func(ctx context.Context, dir string, args ...string) ([]byte, error)

// CLI is the gh-backed code host.
type CLI struct {
	Run Runner // nil → exec gh from PATH
}

var _ ports.CodeHost = (*CLI)(nil)

// New returns a CLI that runs gh from PATH.
func New() *CLI { return &CLI{} }

func execGH(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GH_PROMPT_DISABLED=1", "NO_COLOR=1", "GH_NO_UPDATE_NOTIFIER=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%w: gh is not installed (brew install gh)", ports.ErrCodeHostCLI)
		}
		return nil, classify(strings.TrimSpace(stderr.String()), err)
	}
	return stdout.Bytes(), nil
}

// classify maps gh's stderr onto port errors.
func classify(stderr string, err error) error {
	low := strings.ToLower(stderr)
	switch {
	case strings.Contains(low, "gh auth login"), strings.Contains(low, "not logged"), strings.Contains(low, "authentication"):
		return fmt.Errorf("%w: run `gh auth login`", ports.ErrCodeHostCLI)
	case strings.Contains(low, "no git remotes"), strings.Contains(low, "none of the git remotes"),
		strings.Contains(low, "not a git repository"), strings.Contains(low, "could not determine base repo"):
		return ports.ErrNoCodeHostRemote
	case stderr != "":
		return fmt.Errorf("gh: %s", firstLine(stderr))
	}
	return fmt.Errorf("gh: %w", err)
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}

func (c *CLI) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	if c.Run != nil {
		return c.Run(ctx, dir, args...)
	}
	return execGH(ctx, dir, args...)
}

type prJSON struct {
	Number            int    `json:"number"`
	URL               string `json:"url"`
	Title             string `json:"title"`
	State             string `json:"state"`
	IsDraft           bool   `json:"isDraft"`
	ReviewDecision    string `json:"reviewDecision"`
	StatusCheckRollup []struct {
		Typename   string `json:"__typename"`
		Name       string `json:"name"`
		Context    string `json:"context"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
	} `json:"statusCheckRollup"`
}

// PullRequestFor implements ports.CodeHost.
func (c *CLI) PullRequestFor(ctx context.Context, dir, branch string) (*ports.PullRequest, error) {
	out, err := c.run(ctx, dir, "pr", "list", "--head", branch, "--state", "all", "--limit", "1",
		"--json", "number,url,title,state,isDraft,reviewDecision,statusCheckRollup")
	if err != nil {
		return nil, err
	}
	var prs []prJSON
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, fmt.Errorf("gh: unexpected output: %w", err)
	}
	if len(prs) == 0 {
		return nil, nil
	}
	p := prs[0]
	pr := &ports.PullRequest{Number: p.Number, URL: p.URL, Title: p.Title, State: p.State, Draft: p.IsDraft,
		ReviewDecision: p.ReviewDecision, UnresolvedThreads: -1}
	for _, ch := range p.StatusCheckRollup {
		name := ch.Name
		if name == "" {
			name = ch.Context
		}
		pr.Checks = append(pr.Checks, ports.Check{Name: name, State: checkState(ch.Status, ch.Conclusion, ch.State)})
	}
	if n, err := c.unresolved(ctx, dir, p.URL, p.Number); err == nil {
		pr.UnresolvedThreads = n
	}
	return pr, nil
}

// checkState normalizes CheckRun (status + conclusion) and StatusContext (state).
func checkState(status, conclusion, state string) ports.CheckState {
	if state != "" { // StatusContext
		switch state {
		case "SUCCESS":
			return ports.CheckPass
		case "FAILURE", "ERROR":
			return ports.CheckFail
		}
		return ports.CheckPending
	}
	if status != "" && status != "COMPLETED" {
		return ports.CheckPending
	}
	switch conclusion {
	case "SUCCESS":
		return ports.CheckPass
	case "SKIPPED", "NEUTRAL", "STALE":
		return ports.CheckSkipped
	case "":
		return ports.CheckPending
	}
	return ports.CheckFail // FAILURE, CANCELLED, TIMED_OUT, ACTION_REQUIRED, STARTUP_FAILURE
}

const threadsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    pullRequest(number: $number) { reviewThreads(first: 100) { nodes { isResolved } } }
  }
}`

// unresolved counts unresolved review threads (gh pr has no JSON field for it).
func (c *CLI) unresolved(ctx context.Context, dir, prURL string, number int) (int, error) {
	owner, name, err := ownerRepo(prURL)
	if err != nil {
		return 0, err
	}
	host := "github.com"
	if u, err := url.Parse(prURL); err == nil && u.Host != "" {
		host = u.Host
	}
	out, err := c.run(ctx, dir, "api", "graphql", "--hostname", host,
		"-f", "query="+threadsQuery, "-f", "owner="+owner, "-f", "name="+name, "-F", "number="+strconv.Itoa(number))
	if err != nil {
		return 0, err
	}
	var res struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
						Nodes []struct {
							IsResolved bool `json:"isResolved"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return 0, err
	}
	n := 0
	for _, t := range res.Data.Repository.PullRequest.ReviewThreads.Nodes {
		if !t.IsResolved {
			n++
		}
	}
	return n, nil
}

// ownerRepo extracts OWNER and NAME from https://host/OWNER/NAME/pull/N.
func ownerRepo(prURL string) (string, string, error) {
	u, err := url.Parse(prURL)
	if err != nil {
		return "", "", err
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || parts[2] != "pull" {
		return "", "", fmt.Errorf("unexpected PR url %q", prURL)
	}
	return parts[0], parts[1], nil
}
