// Package linear implements ports.Tracker for Linear (GraphQL API, personal
// API key). Read-only: it never modifies issues.
package linear

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Endpoint is Linear's GraphQL API.
const Endpoint = "https://api.linear.app/graphql"

// Factory builds Linear clients.
type Factory struct {
	HTTP     *http.Client // nil → default with timeout
	Endpoint string       // "" → Endpoint (tests point it at a fake)
}

// Linear builds a client for cfg using the API key token.
func (f Factory) Linear(_ integration.Linear, token string) ports.Tracker {
	hc := f.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	ep := f.Endpoint
	if ep == "" {
		ep = Endpoint
	}
	return &Client{endpoint: ep, token: token, http: hc}
}

// Client is a Linear GraphQL client.
type Client struct {
	endpoint, token string
	http            *http.Client
}

var _ ports.Tracker = (*Client)(nil)

// Name implements ports.Tracker.
func (c *Client) Name() string { return "linear" }

// Test queries the viewer (connectivity + key).
func (c *Client) Test(ctx context.Context) (string, error) {
	var out struct {
		Viewer struct{ Name, Email string } `json:"viewer"`
	}
	if err := c.query(ctx, `query { viewer { name email } }`, nil, &out); err != nil {
		return "", err
	}
	if out.Viewer.Name != "" {
		return out.Viewer.Name, nil
	}
	return out.Viewer.Email, nil
}

const issueFields = `identifier title url branchName priority priorityLabel updatedAt
  state { name type } team { key } assignee { name } labels { nodes { name } }`

type issue struct {
	Identifier    string `json:"identifier"`
	Title         string `json:"title"`
	URL           string `json:"url"`
	BranchName    string `json:"branchName"`
	Description   string `json:"description"`
	Priority      int    `json:"priority"` // 0 none, 1 urgent … 4 low
	PriorityLabel string `json:"priorityLabel"`
	UpdatedAt     string `json:"updatedAt"`
	State         struct{ Name, Type string }
	Team          struct{ Key string }
	Assignee      *struct{ Name string }
	Labels        struct {
		Nodes []struct{ Name string } `json:"nodes"`
	} `json:"labels"`
}

func toTicket(i issue) ticket.Ticket {
	t := ticket.Ticket{
		Key:         i.Identifier,
		Title:       i.Title,
		Status:      i.State.Name,
		StatusDone:  i.State.Type == "completed" || i.State.Type == "canceled",
		URL:         i.URL,
		Branch:      i.BranchName,
		Description: i.Description,
		Source:      ticket.SourceLinear,
	}
	if i.Priority > 0 {
		t.Priority = i.PriorityLabel
	}
	if i.Assignee != nil {
		t.Assignee = i.Assignee.Name
	}
	if i.Team.Key != "" {
		t.Components = []string{i.Team.Key}
	}
	for _, l := range i.Labels.Nodes {
		t.Labels = append(t.Labels, l.Name)
	}
	// Linear has no issue types; a Bug/Feature label picks the branch prefix.
	t.Type = ticket.TypeFromLabels(t.Labels)
	if ts, err := time.Parse(time.RFC3339, i.UpdatedAt); err == nil {
		t.Updated = ts
	}
	return t
}

// ListAssigned implements ports.Tracker: the viewer's open issues
// (not completed/canceled), optionally limited to team keys, ordered by
// priority (urgent first, none last) then most recently updated.
func (c *Client) ListAssigned(ctx context.Context, q ports.TicketQuery) ([]ticket.Ticket, error) {
	limit := q.Limit
	if limit <= 0 || limit > 250 {
		limit = 100
	}
	filter := map[string]any{"state": map[string]any{"type": map[string]any{"nin": []string{"completed", "canceled"}}}}
	if len(q.Projects) > 0 {
		filter["team"] = map[string]any{"key": map[string]any{"in": q.Projects}}
	}
	var out struct {
		Viewer struct {
			AssignedIssues struct {
				Nodes []issue `json:"nodes"`
			} `json:"assignedIssues"`
		} `json:"viewer"`
		Issues struct {
			Nodes []issue `json:"nodes"`
		} `json:"issues"`
	}
	conn := `viewer { assignedIssues(first: $first, filter: $filter, orderBy: updatedAt) { nodes { ` + issueFields + ` } } }`
	if q.AllAssignees {
		conn = `issues(first: $first, filter: $filter, orderBy: updatedAt) { nodes { ` + issueFields + ` } }`
	}
	gql := `query($first: Int!, $filter: IssueFilter) { ` + conn + ` }`
	if err := c.query(ctx, gql, map[string]any{"first": limit, "filter": filter}, &out); err != nil {
		return nil, err
	}
	nodes := out.Viewer.AssignedIssues.Nodes
	if q.AllAssignees {
		nodes = out.Issues.Nodes
	}
	rank := func(p int) int {
		if p == 0 {
			return 5
		}
		return p
	}
	sort.SliceStable(nodes, func(i, j int) bool { return rank(nodes[i].Priority) < rank(nodes[j].Priority) })
	tickets := make([]ticket.Ticket, len(nodes))
	for i, n := range nodes {
		tickets[i] = toTicket(n)
	}
	return tickets, nil
}

// Get implements ports.Tracker; Linear resolves identifiers like ENG-123.
func (c *Client) Get(ctx context.Context, key string, _ []string) (ticket.Ticket, error) {
	var out struct {
		Issue *detailIssue `json:"issue"`
	}
	gql := `query($id: String!) { issue(id: $id) { description ` + issueFields + `
  comments(last: 20) { nodes { body createdAt user { name } } }
  relations { nodes { type relatedIssue { identifier title url state { name } } } }
  inverseRelations { nodes { type issue { identifier title url state { name } } } }
  attachments { nodes { title url } } } }`
	if err := c.query(ctx, gql, map[string]any{"id": key}, &out); err != nil {
		return ticket.Ticket{}, err
	}
	if out.Issue == nil {
		return ticket.Ticket{}, fmt.Errorf("%w: %s", ports.ErrTicketNotFound, key)
	}
	d := out.Issue
	t := toTicket(d.issue)
	rel := map[string]string{"blocks": "blocks", "duplicate": "duplicates", "related": "relates to", "similar": "similar to"}
	inv := map[string]string{"blocks": "is blocked by", "duplicate": "is duplicated by", "related": "relates to", "similar": "similar to"}
	for _, r := range d.Relations.Nodes {
		name := rel[r.Type]
		if name == "" {
			name = r.Type
		}
		t.Links = append(t.Links, ticket.Link{Relation: name, Key: r.RelatedIssue.Identifier, Title: r.RelatedIssue.Title, Status: r.RelatedIssue.State.Name, URL: r.RelatedIssue.URL})
	}
	for _, r := range d.InverseRelations.Nodes {
		name := inv[r.Type]
		if name == "" {
			name = r.Type
		}
		t.Links = append(t.Links, ticket.Link{Relation: name, Key: r.Issue.Identifier, Title: r.Issue.Title, Status: r.Issue.State.Name, URL: r.Issue.URL})
	}
	for _, a := range d.Attachments.Nodes {
		t.Links = append(t.Links, ticket.Link{Relation: "attachment", Title: a.Title, URL: a.URL})
	}
	cs := d.Comments.Nodes
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].CreatedAt < cs[j].CreatedAt })
	for _, c := range cs {
		at, _ := time.Parse(time.RFC3339, c.CreatedAt)
		t.Comments = append(t.Comments, ticket.Comment{Author: c.User.Name, At: at, Body: c.Body})
	}
	return t, nil
}

type relIssue struct {
	Identifier, Title, URL string
	State                  struct{ Name string }
}

type detailIssue struct {
	issue
	Comments struct {
		Nodes []struct {
			Body      string `json:"body"`
			CreatedAt string `json:"createdAt"`
			User      struct{ Name string }
		} `json:"nodes"`
	} `json:"comments"`
	Relations struct {
		Nodes []struct {
			Type         string   `json:"type"`
			RelatedIssue relIssue `json:"relatedIssue"`
		} `json:"nodes"`
	} `json:"relations"`
	InverseRelations struct {
		Nodes []struct {
			Type  string   `json:"type"`
			Issue relIssue `json:"issue"`
		} `json:"nodes"`
	} `json:"inverseRelations"`
	Attachments struct {
		Nodes []struct{ Title, URL string } `json:"nodes"`
	} `json:"attachments"`
}

// Projects implements ports.Tracker: Linear teams (key + name).
func (c *Client) Projects(ctx context.Context) ([]ports.TrackerProject, error) {
	var out struct {
		Teams struct {
			Nodes []struct{ Key, Name string } `json:"nodes"`
		} `json:"teams"`
	}
	if err := c.query(ctx, `query { teams(first: 250) { nodes { key name } } }`, nil, &out); err != nil {
		return nil, err
	}
	ps := make([]ports.TrackerProject, len(out.Teams.Nodes))
	for i, t := range out.Teams.Nodes {
		ps[i] = ports.TrackerProject{Key: t.Key, Name: t.Name}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Key < ps[j].Key })
	return ps, nil
}

type gqlError struct {
	Message    string `json:"message"`
	Extensions struct {
		Code string `json:"code"`
		Type string `json:"type"`
	} `json:"extensions"`
}

func (e gqlError) auth() bool {
	s := strings.ToLower(e.Extensions.Code + " " + e.Extensions.Type + " " + e.Message)
	return strings.Contains(s, "authentication") || strings.Contains(s, "unauthenticated") || strings.Contains(s, "forbidden")
}

func (e gqlError) ratelimited() bool {
	return strings.Contains(strings.ToLower(e.Extensions.Code+" "+e.Extensions.Type), "ratelimit")
}

func (e gqlError) notFound() bool {
	s := strings.ToLower(e.Extensions.Code + " " + e.Message)
	return strings.Contains(s, "not found") || strings.Contains(s, "entity_not_found")
}

// query POSTs a GraphQL request, retrying rate limits and 5xx (3 attempts).
// The key is sent as-is in Authorization (Linear personal API keys) and is
// never logged.
func (c *Client) query(ctx context.Context, gql string, vars map[string]any, out any) error {
	payload, err := json.Marshal(map[string]any{"query": gql, "variables": vars})
	if err != nil {
		return err
	}
	backoff := 500 * time.Millisecond
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", c.token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "no such host") || strings.Contains(err.Error(), "connection refused") {
				return fmt.Errorf("%w: api.linear.app", ports.ErrUnavailable)
			}
			return fmt.Errorf("%w: %w", ports.ErrUnavailable, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()

		var res struct {
			Data   json.RawMessage `json:"data"`
			Errors []gqlError      `json:"errors"`
		}
		_ = json.Unmarshal(body, &res)
		retry := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
		for _, e := range res.Errors {
			switch {
			case e.auth():
				return fmt.Errorf("%w (Linear: %s)", ports.ErrUnauthorized, e.Message)
			case e.ratelimited():
				retry = true
			}
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return fmt.Errorf("%w (HTTP %d from api.linear.app)", ports.ErrUnauthorized, resp.StatusCode)
		case retry && attempt < 3:
			wait := backoff
			if s := resp.Header.Get("Retry-After"); s != "" {
				if n, err := strconv.Atoi(s); err == nil {
					wait = min(time.Duration(n)*time.Second, 30*time.Second)
				}
			}
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return ctx.Err()
			}
			backoff *= 2
			continue
		case len(res.Errors) > 0:
			if res.Errors[0].notFound() {
				return fmt.Errorf("%w: %s", ports.ErrTicketNotFound, res.Errors[0].Message)
			}
			return fmt.Errorf("linear: %s", res.Errors[0].Message)
		case resp.StatusCode != http.StatusOK:
			return fmt.Errorf("linear: HTTP %d", resp.StatusCode)
		}
		if err := json.Unmarshal(res.Data, out); err != nil {
			return fmt.Errorf("linear: unexpected response: %w", err)
		}
		return nil
	}
}
