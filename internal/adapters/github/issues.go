package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Tracker implements ports.Tracker for GitHub Issues through gh. It reads
// only: it never creates, edits, comments on, assigns or closes issues.
type Tracker struct {
	Run Runner // nil → exec gh from PATH
}

var _ ports.Tracker = (*Tracker)(nil)

// Factory builds GitHub trackers (ports.TrackerFactory's GitHub method).
type Factory struct {
	Run Runner // nil → exec gh from PATH
}

// GitHub returns a tracker for a GitHub integration. gh holds the login, so
// the integration config carries nothing the client needs.
func (f Factory) GitHub(integration.GitHub) ports.Tracker { return &Tracker{Run: f.Run} }

const (
	listFields      = "number,title,state,labels,assignees,issueType,updatedAt,url"
	listFieldsOld   = "number,title,state,labels,assignees,updatedAt,url"
	detailFields    = "number,title,body,state,labels,assignees,issueType,updatedAt,url,comments,parent,subIssues,blockedBy,blocking"
	detailFieldsTyp = "number,title,body,state,labels,assignees,issueType,updatedAt,url,comments"
	detailFieldsOld = "number,title,body,state,labels,assignees,updatedAt,url,comments"
)

func (t *Tracker) run(ctx context.Context, args ...string) ([]byte, error) {
	var (
		out []byte
		err error
	)
	if t.Run != nil {
		out, err = t.Run(ctx, "", args...)
	} else {
		out, err = execGH(ctx, "", args...)
	}
	if err != nil {
		return nil, trackerErr(err)
	}
	return out, nil
}

// trackerErr maps the code host errors onto tracker errors, keeping the fix
// text (install gh, gh auth login) in the message.
func trackerErr(err error) error {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case errors.Is(err, ports.ErrCodeHostCLI):
		return fmt.Errorf("%w: %s", ports.ErrUnauthorized, strings.TrimPrefix(msg, ports.ErrCodeHostCLI.Error()+": "))
	case strings.Contains(low, "could not resolve to an issue"), strings.Contains(low, "could not resolve to a repository"):
		return fmt.Errorf("%w: %s", ports.ErrTicketNotFound, msg)
	case strings.Contains(low, "unknown json field"):
		return err
	case strings.Contains(low, "error connecting"), strings.Contains(low, "dial tcp"), strings.Contains(low, "timeout"),
		strings.Contains(low, "no such host"), strings.Contains(low, "connection refused"), strings.Contains(low, "http 5"):
		return fmt.Errorf("%w: %s", ports.ErrUnavailable, msg)
	}
	return err
}

func unknownField(err error) bool {
	return err != nil && strings.Contains(strings.ToLower(err.Error()), "unknown json field")
}

// Name implements ports.Tracker.
func (t *Tracker) Name() string { return ticket.SourceGitHub }

// Test implements ports.Tracker: the gh login.
func (t *Tracker) Test(ctx context.Context) (string, error) {
	out, err := t.run(ctx, "api", "user", "--jq", ".login")
	if err != nil {
		return "", err
	}
	login := strings.TrimSpace(string(out))
	if login == "" {
		return "", fmt.Errorf("%w: gh returned no login · run `gh auth login`", ports.ErrUnauthorized)
	}
	return login, nil
}

// Projects implements ports.Tracker. A GitHub environment's repository comes
// from its origin remote, not from the tracker, so there is nothing to list.
func (t *Tracker) Projects(context.Context) ([]ports.TrackerProject, error) { return nil, nil }

type namedJSON struct {
	Name  string `json:"name"`
	Login string `json:"login"`
}

type linkJSON struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	State      string `json:"state"`
	URL        string `json:"url"`
	Repository struct {
		NameWithOwner string `json:"nameWithOwner"`
	} `json:"repository"`
}

type linkListJSON struct {
	Nodes []linkJSON `json:"nodes"`
}

type issueJSON struct {
	Number    int         `json:"number"`
	Title     string      `json:"title"`
	Body      string      `json:"body"`
	State     string      `json:"state"`
	URL       string      `json:"url"`
	UpdatedAt string      `json:"updatedAt"`
	Labels    []namedJSON `json:"labels"`
	Assignees []namedJSON `json:"assignees"`
	IssueType *namedJSON  `json:"issueType"`
	Comments  []struct {
		Author    namedJSON `json:"author"`
		Body      string    `json:"body"`
		CreatedAt string    `json:"createdAt"`
	} `json:"comments"`
	Parent    *linkJSON     `json:"parent"`
	SubIssues *linkListJSON `json:"subIssues"`
	BlockedBy *linkListJSON `json:"blockedBy"`
	Blocking  *linkListJSON `json:"blocking"`
}

func (i issueJSON) ticket(repo string) ticket.Ticket {
	t := ticket.Ticket{
		Key:        integration.GitHubKeyPrefix(repo) + "-" + strconv.Itoa(i.Number),
		Title:      i.Title,
		Status:     stateName(i.State),
		StatusDone: strings.EqualFold(i.State, "closed"),
		URL:        i.URL,
		Source:     ticket.SourceGitHub,
	}
	for _, l := range i.Labels {
		t.Labels = append(t.Labels, l.Name)
	}
	var who []string
	for _, a := range i.Assignees {
		who = append(who, a.Login)
	}
	t.Assignee = strings.Join(who, ", ")
	// The issue type wins when it names a kind; a generic one ("Task") gives
	// way to a kind label (bug, enhancement…) and is kept only without one.
	t.Type = ticket.TypeFromLabels(t.Labels)
	if i.IssueType != nil && i.IssueType.Name != "" &&
		(ticket.KindOf(i.IssueType.Name) != ticket.KindDefault || t.Type == "") {
		t.Type = i.IssueType.Name
	}
	if ts, err := time.Parse(time.RFC3339, i.UpdatedAt); err == nil {
		t.Updated = ts
	}
	return t
}

func stateName(s string) string {
	switch strings.ToUpper(s) {
	case "OPEN":
		return "Open"
	case "CLOSED":
		return "Closed"
	}
	return s
}

// ListAssigned implements ports.Tracker: open issues assigned to the gh user
// in each project (owner/repo), most recently updated first. gh issue list
// never returns pull requests.
func (t *Tracker) ListAssigned(ctx context.Context, q ports.TicketQuery) ([]ticket.Ticket, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	var all []ticket.Ticket
	for _, repo := range q.Projects {
		args := func(fields string) []string {
			a := []string{"issue", "list", "-R", "github.com/" + repo}
			if !q.AllAssignees {
				a = append(a, "--assignee", "@me")
			}
			return append(a, "--state", "open", "--limit", strconv.Itoa(limit), "--json", fields)
		}
		out, err := t.run(ctx, args(listFields)...)
		if unknownField(err) { // older gh without issueType
			out, err = t.run(ctx, args(listFieldsOld)...)
		}
		if err != nil {
			return nil, err
		}
		var issues []issueJSON
		if err := json.Unmarshal(out, &issues); err != nil {
			return nil, fmt.Errorf("gh: unexpected output: %w", err)
		}
		for _, i := range issues {
			all = append(all, i.ticket(repo))
		}
	}
	sort.SliceStable(all, func(a, b int) bool { return all[a].Updated.After(all[b].Updated) })
	return all, nil
}

// Get implements ports.Tracker: key is PREFIX-N, resolved against the bound
// projects by their key prefix.
func (t *Tracker) Get(ctx context.Context, key string, projects []string) (ticket.Ticket, error) {
	prefix, num, ok := strings.Cut(key, "-")
	n, err := strconv.Atoi(num)
	if !ok || err != nil || n <= 0 {
		return ticket.Ticket{}, fmt.Errorf("%w: %s", ports.ErrTicketNotFound, key)
	}
	repo := ""
	for _, p := range projects {
		if integration.GitHubKeyPrefix(p) == prefix {
			repo = p
			break
		}
	}
	if repo == "" {
		return ticket.Ticket{}, fmt.Errorf("%w: %s isn't in %s", ports.ErrTicketNotFound, key, strings.Join(projects, ", "))
	}
	args := func(fields string) []string {
		return []string{"issue", "view", strconv.Itoa(n), "-R", "github.com/" + repo, "--json", fields}
	}
	// Older gh releases lack the link fields, and older ones also the type:
	// drop one group at a time so the type survives when only links are missing.
	var out []byte
	for _, fields := range []string{detailFields, detailFieldsTyp, detailFieldsOld} {
		if out, err = t.run(ctx, args(fields)...); !unknownField(err) {
			break
		}
	}
	if err != nil {
		return ticket.Ticket{}, err
	}
	var i issueJSON
	if err := json.Unmarshal(out, &i); err != nil {
		return ticket.Ticket{}, fmt.Errorf("gh: unexpected output: %w", err)
	}
	tk := i.ticket(repo)
	tk.Description = i.Body
	comments := i.Comments
	if len(comments) > ticket.MaxComments {
		comments = comments[len(comments)-ticket.MaxComments:]
	}
	for _, c := range comments {
		at, _ := time.Parse(time.RFC3339, c.CreatedAt)
		tk.Comments = append(tk.Comments, ticket.Comment{Author: c.Author.Login, At: at, Body: c.Body})
	}
	link := func(rel string, l linkJSON) {
		tk.Links = append(tk.Links, issueLink(rel, l, repo))
	}
	if i.Parent != nil && i.Parent.Number > 0 {
		link("parent", *i.Parent)
	}
	for _, group := range []struct {
		rel  string
		list *linkListJSON
	}{{"sub-issue", i.SubIssues}, {"blocked by", i.BlockedBy}, {"blocks", i.Blocking}} {
		if group.list != nil {
			for _, l := range group.list.Nodes {
				link(group.rel, l)
			}
		}
	}
	return tk, nil
}

// issueLink keys same-repository issues as PREFIX-N; other repositories'
// issues have no key and show owner/repo#N in the title.
func issueLink(rel string, l linkJSON, repo string) ticket.Link {
	other := l.Repository.NameWithOwner
	if other == "" {
		other = repoFromIssueURL(l.URL)
	}
	out := ticket.Link{Relation: rel, Title: l.Title, Status: stateName(l.State), URL: l.URL}
	if other == "" || strings.EqualFold(other, repo) {
		out.Key = integration.GitHubKeyPrefix(repo) + "-" + strconv.Itoa(l.Number)
		return out
	}
	out.Title = strings.TrimSpace(fmt.Sprintf("%s#%d %s", other, l.Number, l.Title))
	return out
}

// repoFromIssueURL extracts owner/repo from https://github.com/o/r/issues/N.
func repoFromIssueURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 2 {
		return ""
	}
	return parts[0] + "/" + parts[1]
}
