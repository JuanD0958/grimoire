// Package jira implements ports.Tracker for Jira Cloud (REST v3, email + API
// token Basic auth). Read-only: it never modifies issues.
package jira

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// Factory builds Jira clients.
type Factory struct {
	HTTP *http.Client // nil → default with timeout
}

// Jira implements ports.TrackerFactory.
func (f Factory) Jira(cfg integration.Jira, token string) ports.Tracker {
	hc := f.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	return &Client{site: strings.TrimRight(cfg.Site, "/"), email: cfg.Email, token: token, http: hc}
}

// Client is a Jira Cloud REST v3 client.
type Client struct {
	site, email, token string
	http               *http.Client
}

var _ ports.Tracker = (*Client)(nil)

// listFields are fetched for the list view; description only on Get.
const listFields = "summary,status,priority,issuetype,components,labels,assignee,updated"

func (c *Client) Name() string { return "jira" }

// Test calls /myself (connectivity + credentials).
func (c *Client) Test(ctx context.Context) (string, error) {
	var me struct {
		DisplayName  string `json:"displayName"`
		EmailAddress string `json:"emailAddress"`
	}
	if err := c.get(ctx, "/rest/api/3/myself", nil, &me); err != nil {
		return "", err
	}
	if me.DisplayName != "" {
		return me.DisplayName, nil
	}
	return me.EmailAddress, nil
}

// JQL builds the default assigned-tickets query.
func JQL(q ports.TicketQuery) string {
	parts := []string{"statusCategory != Done"}
	if !q.AllAssignees {
		parts = append([]string{"assignee = currentUser()"}, parts...)
	}
	if len(q.Projects) > 0 {
		quoted := make([]string, len(q.Projects))
		for i, p := range q.Projects {
			quoted[i] = `"` + strings.ReplaceAll(p, `"`, "") + `"`
		}
		parts = append(parts, "project in ("+strings.Join(quoted, ", ")+")")
	}
	if strings.TrimSpace(q.Extra) != "" {
		parts = append(parts, "("+q.Extra+")")
	}
	return strings.Join(parts, " AND ") + " ORDER BY priority DESC, updated DESC"
}

type issue struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Status  struct {
			Name           string `json:"name"`
			StatusCategory struct {
				Key string `json:"key"`
			} `json:"statusCategory"`
		} `json:"status"`
		Priority   *struct{ Name string }  `json:"priority"`
		IssueType  struct{ Name string }   `json:"issuetype"`
		Components []struct{ Name string } `json:"components"`
		Labels     []string                `json:"labels"`
		Assignee   *struct {
			DisplayName string `json:"displayName"`
		} `json:"assignee"`
		Updated     string          `json:"updated"`
		Description json.RawMessage `json:"description"`
		Comment     *struct {
			Comments []struct {
				Author struct {
					DisplayName string `json:"displayName"`
				} `json:"author"`
				Created string          `json:"created"`
				Body    json.RawMessage `json:"body"`
			} `json:"comments"`
		} `json:"comment"`
		IssueLinks []struct {
			Type struct {
				Inward  string `json:"inward"`
				Outward string `json:"outward"`
			} `json:"type"`
			InwardIssue  *linkedIssue `json:"inwardIssue"`
			OutwardIssue *linkedIssue `json:"outwardIssue"`
		} `json:"issuelinks"`
	} `json:"fields"`
}

type linkedIssue struct {
	Key    string `json:"key"`
	Fields struct {
		Summary string `json:"summary"`
		Status  struct {
			Name string `json:"name"`
		} `json:"status"`
	} `json:"fields"`
}

func (c *Client) toTicket(i issue) ticket.Ticket {
	t := ticket.Ticket{
		Key:        i.Key,
		Title:      i.Fields.Summary,
		Status:     i.Fields.Status.Name,
		StatusDone: i.Fields.Status.StatusCategory.Key == "done",
		Type:       i.Fields.IssueType.Name,
		Labels:     i.Fields.Labels,
		URL:        c.site + "/browse/" + i.Key,
		Source:     ticket.SourceJira,
	}
	if i.Fields.Priority != nil {
		t.Priority = i.Fields.Priority.Name
	}
	if i.Fields.Assignee != nil {
		t.Assignee = i.Fields.Assignee.DisplayName
	}
	for _, comp := range i.Fields.Components {
		t.Components = append(t.Components, comp.Name)
	}
	if ts, err := time.Parse("2006-01-02T15:04:05.000-0700", i.Fields.Updated); err == nil {
		t.Updated = ts
	}
	if len(i.Fields.Description) > 0 && string(i.Fields.Description) != "null" {
		t.Description = ADFToMarkdown(i.Fields.Description)
	}
	return t
}

// ListAssigned implements ports.Tracker using /rest/api/3/search/jql
// (token-based pagination; the old /search endpoint is retired).
func (c *Client) ListAssigned(ctx context.Context, q ports.TicketQuery) ([]ticket.Ticket, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	var out []ticket.Ticket
	next := ""
	for len(out) < limit {
		params := url.Values{
			"jql":        {JQL(q)},
			"fields":     {listFields},
			"maxResults": {strconv.Itoa(min(50, limit-len(out)))},
		}
		if next != "" {
			params.Set("nextPageToken", next)
		}
		var page struct {
			Issues        []issue `json:"issues"`
			NextPageToken string  `json:"nextPageToken"`
			IsLast        bool    `json:"isLast"`
		}
		if err := c.get(ctx, "/rest/api/3/search/jql", params, &page); err != nil {
			return nil, err
		}
		for _, i := range page.Issues {
			out = append(out, c.toTicket(i))
		}
		if page.IsLast || page.NextPageToken == "" || len(page.Issues) == 0 {
			break
		}
		next = page.NextPageToken
	}
	return out, nil
}

// Get implements ports.Tracker (includes the description).
func (c *Client) Get(ctx context.Context, key string, _ []string) (ticket.Ticket, error) {
	var i issue
	params := url.Values{"fields": {listFields + ",description,comment,issuelinks"}}
	if err := c.get(ctx, "/rest/api/3/issue/"+url.PathEscape(key), params, &i); err != nil {
		return ticket.Ticket{}, err
	}
	t := c.toTicket(i)
	for _, l := range i.Fields.IssueLinks {
		switch {
		case l.OutwardIssue != nil:
			t.Links = append(t.Links, ticket.Link{Relation: l.Type.Outward, Key: l.OutwardIssue.Key, Title: l.OutwardIssue.Fields.Summary,
				Status: l.OutwardIssue.Fields.Status.Name, URL: c.site + "/browse/" + l.OutwardIssue.Key})
		case l.InwardIssue != nil:
			t.Links = append(t.Links, ticket.Link{Relation: l.Type.Inward, Key: l.InwardIssue.Key, Title: l.InwardIssue.Fields.Summary,
				Status: l.InwardIssue.Fields.Status.Name, URL: c.site + "/browse/" + l.InwardIssue.Key})
		}
	}
	// Remote links: Confluence pages and other web links (best effort).
	var remote []struct {
		Relationship string `json:"relationship"`
		Object       struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"object"`
	}
	if err := c.get(ctx, "/rest/api/3/issue/"+url.PathEscape(key)+"/remotelink", nil, &remote); err == nil {
		for _, r := range remote {
			rel := r.Relationship
			if rel == "" {
				rel = "web link"
			}
			t.Links = append(t.Links, ticket.Link{Relation: rel, Title: r.Object.Title, URL: r.Object.URL})
		}
	}
	if i.Fields.Comment != nil {
		cs := i.Fields.Comment.Comments
		if len(cs) > ticket.MaxComments {
			cs = cs[len(cs)-ticket.MaxComments:]
		}
		for _, cm := range cs {
			at, _ := time.Parse("2006-01-02T15:04:05.000-0700", cm.Created)
			t.Comments = append(t.Comments, ticket.Comment{Author: cm.Author.DisplayName, At: at, Body: ADFToMarkdown(cm.Body)})
		}
	}
	return t, nil
}

// Projects implements ports.Tracker.
func (c *Client) Projects(ctx context.Context) ([]ports.TrackerProject, error) {
	var out []ports.TrackerProject
	for start := 0; start < 1000; {
		var page struct {
			Values []struct{ Key, Name string } `json:"values"`
			IsLast bool                         `json:"isLast"`
		}
		params := url.Values{"startAt": {strconv.Itoa(start)}, "maxResults": {"50"}, "orderBy": {"key"}}
		if err := c.get(ctx, "/rest/api/3/project/search", params, &page); err != nil {
			return nil, err
		}
		for _, v := range page.Values {
			out = append(out, ports.TrackerProject{Key: v.Key, Name: v.Name})
		}
		if page.IsLast || len(page.Values) == 0 {
			break
		}
		start += len(page.Values)
	}
	return out, nil
}

// get performs a GET with Basic auth, honoring Retry-After on 429 and
// backing off on 5xx (up to 3 attempts). Headers are never logged.
func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	u := c.site + path
	if len(params) > 0 {
		u += "?" + params.Encode()
	}
	backoff := 500 * time.Millisecond
	for attempt := 1; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(c.email, c.token)
		req.Header.Set("Accept", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "no such host") || strings.Contains(err.Error(), "connection refused") {
				return fmt.Errorf("%w: %s", ports.ErrUnavailable, hostOnly(c.site))
			}
			return fmt.Errorf("%w: %w", ports.ErrUnavailable, err)
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()

		switch {
		case resp.StatusCode == http.StatusOK:
			if err := json.Unmarshal(body, out); err != nil {
				return fmt.Errorf("jira: unexpected response from %s: %w", path, err)
			}
			return nil
		case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
			return fmt.Errorf("%w (HTTP %d from %s)", ports.ErrUnauthorized, resp.StatusCode, hostOnly(c.site))
		case resp.StatusCode == http.StatusNotFound:
			return fmt.Errorf("%w: %s", ports.ErrTicketNotFound, path)
		case (resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500) && attempt < 3:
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
		default:
			return fmt.Errorf("jira: HTTP %d from %s: %s", resp.StatusCode, path, errorMessages(body))
		}
	}
}

func hostOnly(site string) string {
	if u, err := url.Parse(site); err == nil {
		return u.Host
	}
	return site
}

// errorMessages extracts Jira's errorMessages (never the request).
func errorMessages(body []byte) string {
	var e struct {
		ErrorMessages []string          `json:"errorMessages"`
		Errors        map[string]string `json:"errors"`
	}
	if json.Unmarshal(body, &e) == nil {
		msgs := e.ErrorMessages
		for k, v := range e.Errors {
			msgs = append(msgs, k+": "+v)
		}
		if len(msgs) > 0 {
			return strings.Join(msgs, "; ")
		}
	}
	return "unexpected response"
}
