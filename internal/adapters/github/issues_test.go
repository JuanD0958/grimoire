package github

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Fixtures follow real gh 2.98 output (gh issue list / view --json).
const issueList = `[
 {"assignees":[{"id":"U1","login":"octocat","name":""}],"issueType":null,"labels":[{"id":"L1","name":"ui","color":"fff"},{"id":"L2","name":"enhancement","color":"a2eeef"}],
  "number":4,"state":"OPEN","title":"Older","updatedAt":"2026-12-08T10:00:00Z","url":"https://github.com/JuanD0958/grimoire/issues/4"},
 {"assignees":[{"id":"U1","login":"octocat","name":""}],"issueType":{"color":"RED","description":"An unexpected problem","id":"IT_1","name":"Bug"},"labels":[{"id":"L2","name":"enhancement","color":"a2eeef"}],
  "number":6,"state":"OPEN","title":"Settings - Integrations - Add support for GitHub Issues","updatedAt":"2026-12-15T17:43:30Z","url":"https://github.com/JuanD0958/grimoire/issues/6"}]`

const issueView = `{"assignees":[{"id":"U1","login":"octocat","name":""}],
 "blockedBy":{"nodes":[{"number":3,"title":"Port change","state":"OPEN","url":"https://github.com/JuanD0958/grimoire/issues/3","repository":{"nameWithOwner":"JuanD0958/grimoire"}}],"totalCount":1},
 "blocking":{"nodes":[{"number":9,"title":"Docs","state":"OPEN","url":"https://github.com/acme/docs/issues/9"}],"totalCount":1},
 "body":"Add support for ` + "`GitHub Issues`" + `","comments":[
  {"author":{"login":"a"},"authorAssociation":"NONE","body":"first","createdAt":"2026-12-10T10:00:00Z"},
  {"author":{"login":"b"},"authorAssociation":"NONE","body":"second","createdAt":"2026-12-11T10:00:00Z"},
  {"author":{"login":"c"},"authorAssociation":"NONE","body":"third","createdAt":"2026-12-12T10:00:00Z"}],
 "issueType":null,"labels":[],"number":6,
 "parent":{"number":2,"title":"Trackers epic","state":"OPEN","url":"https://github.com/JuanD0958/grimoire/issues/2"},
 "state":"OPEN","subIssues":{"nodes":[],"totalCount":0},"title":"Settings - Integrations - Add support for GitHub Issues",
 "updatedAt":"2026-12-15T17:43:30Z","url":"https://github.com/JuanD0958/grimoire/issues/6"}`

func fake(fn func(args []string) ([]byte, error)) (*Tracker, *[][]string) {
	var calls [][]string
	return &Tracker{Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls = append(calls, args)
		return fn(args)
	}}, &calls
}

func TestTrackerTest(t *testing.T) {
	tr, calls := fake(func([]string) ([]byte, error) { return []byte("octocat\n"), nil })
	if got, err := tr.Test(context.Background()); err != nil || got != "octocat" {
		t.Fatalf("%q %v", got, err)
	}
	if strings.Join((*calls)[0], " ") != "api user --jq .login" {
		t.Errorf("%v", *calls)
	}
	for _, c := range []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: gh is not installed (brew install gh)", ports.ErrCodeHostCLI), "brew install gh"},
		{fmt.Errorf("%w: run `gh auth login`", ports.ErrCodeHostCLI), "gh auth login"},
	} {
		tr, _ := fake(func([]string) ([]byte, error) { return nil, c.err })
		_, err := tr.Test(context.Background())
		if !errors.Is(err, ports.ErrUnauthorized) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: want ErrUnauthorized with %q", err, c.want)
		}
	}
	tr, _ = fake(func([]string) ([]byte, error) { return nil, errors.New("gh: error connecting to api.github.com") })
	if _, err := tr.Test(context.Background()); !errors.Is(err, ports.ErrUnavailable) {
		t.Errorf("offline: %v", err)
	}
	if tr.Name() != "github" {
		t.Error(tr.Name())
	}
	if p, err := tr.Projects(context.Background()); p != nil || err != nil {
		t.Errorf("projects %v %v", p, err)
	}
}

func TestListAssigned(t *testing.T) {
	tr, calls := fake(func([]string) ([]byte, error) { return []byte(issueList), nil })
	got, err := tr.ListAssigned(context.Background(), ports.TicketQuery{Projects: []string{"JuanD0958/grimoire"}, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	want := "issue list -R github.com/JuanD0958/grimoire --assignee @me --state open --limit 200 --json " + listFields
	if strings.Join((*calls)[0], " ") != want {
		t.Errorf("args %v", (*calls)[0])
	}
	if len(got) != 2 || got[0].Key != "GRIMOIRE-6" || got[1].Key != "GRIMOIRE-4" {
		t.Fatalf("order/keys: %+v", got)
	}
	g := got[0]
	if g.Type != "Bug" || g.Status != "Open" || g.StatusDone || g.Assignee != "octocat" || g.Source != ticket.SourceGitHub ||
		g.URL != "https://github.com/JuanD0958/grimoire/issues/6" || g.Updated.IsZero() || len(g.Labels) != 1 {
		t.Errorf("%+v", g)
	}
	if got[1].Type != "enhancement" { // label fallback
		t.Errorf("label fallback: %q", got[1].Type)
	}
}

func TestListAssignedOldGH(t *testing.T) {
	tr, calls := fake(func(args []string) ([]byte, error) {
		if strings.Contains(args[len(args)-1], "issueType") {
			return nil, errors.New(`gh: Unknown JSON field: "issueType"`)
		}
		return []byte(`[{"number":1,"title":"x","state":"OPEN","labels":[{"name":"bug"}],"updatedAt":"2026-12-01T00:00:00Z"}]`), nil
	})
	got, err := tr.ListAssigned(context.Background(), ports.TicketQuery{Projects: []string{"acme/web-app.v2"}})
	if err != nil || len(got) != 1 || got[0].Key != "WEB_APP_V2-1" || got[0].Type != "bug" || len(*calls) != 2 {
		t.Errorf("%+v %v %d", got, err, len(*calls))
	}
}

func TestGet(t *testing.T) {
	tr, calls := fake(func([]string) ([]byte, error) { return []byte(issueView), nil })
	got, err := tr.Get(context.Background(), "GRIMOIRE-6", []string{"JuanD0958/grimoire"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "issue view 6 -R github.com/JuanD0958/grimoire --json " + detailFields; strings.Join((*calls)[0], " ") != want {
		t.Errorf("args %v", (*calls)[0])
	}
	if got.Key != "GRIMOIRE-6" || got.Description != "Add support for `GitHub Issues`" || got.Type != "" {
		t.Errorf("%+v", got)
	}
	if len(got.Comments) != 3 || got.Comments[0].Body != "first" || got.Comments[2].Author != "c" || got.Comments[0].At.IsZero() {
		t.Errorf("comments %+v", got.Comments)
	}
	links := map[string]ticket.Link{}
	for _, l := range got.Links {
		links[l.Relation] = l
	}
	if p := links["parent"]; p.Key != "GRIMOIRE-2" || p.Title != "Trackers epic" || p.Status != "Open" {
		t.Errorf("parent %+v", p)
	}
	if b := links["blocked by"]; b.Key != "GRIMOIRE-3" {
		t.Errorf("blocked by %+v", b)
	}
	if o := links["blocks"]; o.Key != "" || o.Title != "acme/docs#9 Docs" {
		t.Errorf("other repo %+v", o)
	}
	md := got.Markdown(got.Updated)
	if !strings.Contains(md, "- **Source:** github") || !strings.Contains(md, "parent: **GRIMOIRE-2** Trackers epic (Open)") {
		t.Errorf("markdown:\n%s", md)
	}
}

func TestGetKeepsLatestComments(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"number":6,"title":"t","state":"OPEN","comments":[`)
	for i := 0; i < ticket.MaxComments+5; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"author":{"login":"u"},"body":"c%d","createdAt":"2026-12-01T00:00:00Z"}`, i)
	}
	b.WriteString(`]}`)
	tr, _ := fake(func([]string) ([]byte, error) { return []byte(b.String()), nil })
	got, err := tr.Get(context.Background(), "GRIMOIRE-6", []string{"JuanD0958/grimoire"})
	if err != nil || len(got.Comments) != ticket.MaxComments || got.Comments[0].Body != "c5" {
		t.Errorf("%d %v", len(got.Comments), err)
	}
}

func TestGetNotFound(t *testing.T) {
	tr, calls := fake(func([]string) ([]byte, error) {
		return nil, errors.New("gh: GraphQL: Could not resolve to an issue or pull request with the number of 999. (repository.issue)")
	})
	ctx := context.Background()
	for _, key := range []string{"OTHER-6", "GRIMOIRE-x", "GRIMOIRE"} {
		if _, err := tr.Get(ctx, key, []string{"JuanD0958/grimoire"}); !errors.Is(err, ports.ErrTicketNotFound) {
			t.Errorf("%s: %v", key, err)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("gh called for a foreign key: %v", *calls)
	}
	if _, err := tr.Get(ctx, "GRIMOIRE-999", []string{"JuanD0958/grimoire"}); !errors.Is(err, ports.ErrTicketNotFound) {
		t.Errorf("999: %v", err)
	}
}

func TestGetOldGH(t *testing.T) {
	tr, calls := fake(func(args []string) ([]byte, error) {
		if strings.Contains(args[len(args)-1], "parent") {
			return nil, errors.New(`gh: Unknown JSON field: "parent"`)
		}
		return []byte(`{"number":6,"title":"t","state":"CLOSED","body":"b","labels":[{"name":"bug"}]}`), nil
	})
	got, err := tr.Get(context.Background(), "GRIMOIRE-6", []string{"JuanD0958/grimoire"})
	if err != nil || got.Type != "bug" || !got.StatusDone || len(got.Links) != 0 || len(*calls) != 2 {
		t.Errorf("%+v %v", got, err)
	}
}

func TestFactory(t *testing.T) {
	if (Factory{}).GitHub(integration.GitHub{ID: "personal"}).Name() != "github" {
		t.Error("factory")
	}
}

func TestGetFieldFallbacks(t *testing.T) {
	const body = `{"number":6,"title":"t","state":"OPEN","issueType":{"name":"Bug"},"labels":[]}`
	for _, c := range []struct {
		name      string
		unknown   string // first JSON field this gh doesn't know
		wantType  string
		wantCalls int
	}{
		{"links missing keeps the type", "parent", "Bug", 2},
		{"type missing too", "issueType", "", 3},
	} {
		tr, calls := fake(func(args []string) ([]byte, error) {
			if strings.Contains(args[len(args)-1], c.unknown) {
				return nil, fmt.Errorf("gh: Unknown JSON field: %q", c.unknown)
			}
			if c.unknown == "issueType" {
				return []byte(`{"number":6,"title":"t","state":"OPEN"}`), nil
			}
			return []byte(body), nil
		})
		got, err := tr.Get(context.Background(), "GRIMOIRE-6", []string{"JuanD0958/grimoire"})
		if err != nil || got.Type != c.wantType || len(*calls) != c.wantCalls {
			t.Errorf("%s: type=%q calls=%d err=%v", c.name, got.Type, len(*calls), err)
		}
	}
}

func TestIssueTypeVersusLabels(t *testing.T) {
	for _, c := range []struct {
		issueType string
		labels    []string
		want      string
	}{
		{"Bug", []string{"enhancement"}, "Bug"},      // a kind type wins
		{"Task", []string{"ui", "bug"}, "bug"},       // a generic type gives way to a kind label
		{"Task", []string{"ui"}, "Task"},             // and is kept without one
		{"", []string{"enhancement"}, "enhancement"}, // no type: label
		{"", nil, ""},
	} {
		i := issueJSON{Number: 1}
		if c.issueType != "" {
			i.IssueType = &namedJSON{Name: c.issueType}
		}
		for _, l := range c.labels {
			i.Labels = append(i.Labels, namedJSON{Name: l})
		}
		if got := i.ticket("o/r").Type; got != c.want {
			t.Errorf("type %q labels %v → %q, want %q", c.issueType, c.labels, got, c.want)
		}
	}
}
