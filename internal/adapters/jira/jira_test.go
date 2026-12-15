package jira

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func TestADFToMarkdown(t *testing.T) {
	doc := `{"type":"doc","version":1,"content":[
	 {"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Context"}]},
	 {"type":"paragraph","content":[
	   {"type":"text","text":"Retry "},{"type":"text","text":"webhooks","marks":[{"type":"strong"}]},
	   {"type":"text","text":" per "},{"type":"text","text":"RFC","marks":[{"type":"link","attrs":{"href":"https://x/rfc"}}]},
	   {"type":"text","text":" — ask "},{"type":"mention","attrs":{"id":"1","text":"@Ana"}},
	   {"type":"hardBreak"},{"type":"text","text":"use "},{"type":"text","text":"backoff()","marks":[{"type":"code"}]}]},
	 {"type":"bulletList","content":[
	   {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"one"}]}]},
	   {"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"two"}]},
	     {"type":"orderedList","content":[{"type":"listItem","content":[{"type":"paragraph","content":[{"type":"text","text":"nested"}]}]}]}]}]},
	 {"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"x := 1\ny := 2"}]},
	 {"type":"panel","attrs":{"panelType":"warning"},"content":[{"type":"paragraph","content":[{"type":"text","text":"careful"}]}]},
	 {"type":"table","content":[
	   {"type":"tableRow","content":[{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"A"}]}]},{"type":"tableHeader","content":[{"type":"paragraph","content":[{"type":"text","text":"B"}]}]}]},
	   {"type":"tableRow","content":[{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"1"}]}]},{"type":"tableCell","content":[{"type":"paragraph","content":[{"type":"text","text":"2|3"}]}]}]}]},
	 {"type":"mediaSingle","content":[{"type":"media","attrs":{"id":"x"}}]},
	 {"type":"someFutureNode","content":[{"type":"text","text":"kept text"}]}
	]}`
	got := ADFToMarkdown([]byte(doc))
	for _, want := range []string{
		"## Context",
		"Retry **webhooks** per [RFC](https://x/rfc) — ask @Ana  \nuse `backoff()`",
		"- one\n- two\n  1. nested",
		"```go\nx := 1\ny := 2\n```",
		"> **WARNING:**\n> careful",
		"| A | B |\n| --- | --- |\n| 1 | 2\\|3 |",
		"_[attachment]_",
		"kept text",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestJQL(t *testing.T) {
	got := JQL(ports.TicketQuery{Projects: []string{"ESM", "WEB"}, Extra: `component = "api"`})
	want := `assignee = currentUser() AND statusCategory != Done AND project in ("ESM", "WEB") AND (component = "api") ORDER BY priority DESC, updated DESC`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func fakeJira(t *testing.T, h http.HandlerFunc) ports.Tracker {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return Factory{}.Jira(integration.Jira{Site: srv.URL, Email: "me@x.com"}, "tok")
}

func TestListAssignedPaginatesAndMaps(t *testing.T) {
	tr := fakeJira(t, func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me@x.com" || p != "tok" {
			w.WriteHeader(401)
			return
		}
		if r.URL.Path != "/rest/api/3/search/jql" || !strings.Contains(r.URL.Query().Get("jql"), "assignee = currentUser()") {
			t.Errorf("unexpected %s", r.URL)
		}
		if r.URL.Query().Get("nextPageToken") == "" {
			_, _ = w.Write([]byte(`{"issues":[{"key":"ESM-1","fields":{"summary":"One","status":{"name":"In Progress","statusCategory":{"key":"indeterminate"}},"priority":{"name":"High"},"issuetype":{"name":"Bug"},"components":[{"name":"api"}],"labels":["x"],"assignee":{"displayName":"Me"},"updated":"2026-12-01T10:00:00.000+0000"}}],"nextPageToken":"p2","isLast":false}`))
			return
		}
		_, _ = w.Write([]byte(`{"issues":[{"key":"ESM-2","fields":{"summary":"Two","status":{"name":"To Do","statusCategory":{"key":"new"}},"issuetype":{"name":"Story"}}}],"isLast":true}`))
	})
	got, err := tr.ListAssigned(context.Background(), ports.TicketQuery{Projects: []string{"ESM"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Key != "ESM-1" || got[0].Priority != "High" || got[0].Type != "Bug" ||
		got[0].Components[0] != "api" || !strings.HasSuffix(got[0].URL, "/browse/ESM-1") || got[0].Updated.IsZero() || got[1].Priority != "" {
		t.Errorf("%+v", got)
	}
}

func TestErrorsAndRetry(t *testing.T) {
	tr := fakeJira(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	if _, err := tr.Test(context.Background()); !errors.Is(err, ports.ErrUnauthorized) {
		t.Errorf("401: %v", err)
	}
	var calls atomic.Int32
	tr = fakeJira(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(429)
			return
		}
		_, _ = w.Write([]byte(`{"displayName":"Ana"}`))
	})
	if name, err := tr.Test(context.Background()); err != nil || name != "Ana" || calls.Load() != 2 {
		t.Errorf("retry: %q %v calls=%d", name, err, calls.Load())
	}
	down := Factory{}.Jira(integration.Jira{Site: "https://127.0.0.1:1", Email: "a"}, "tok")
	if _, err := down.Test(context.Background()); !errors.Is(err, ports.ErrUnavailable) {
		t.Errorf("offline: %v", err)
	}
	tr = fakeJira(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"errorMessages":["The value 'NOPE' does not exist for the field 'project'."]}`))
	})
	if _, err := tr.ListAssigned(context.Background(), ports.TicketQuery{Projects: []string{"NOPE"}}); err == nil || !strings.Contains(err.Error(), "does not exist") || strings.Contains(err.Error(), "tok") {
		t.Errorf("400: %v", err)
	}
}

func TestGetWithCommentsAndLinks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rest/api/3/issue/ESM-1":
			if !strings.Contains(r.URL.Query().Get("fields"), "comment,issuelinks") {
				t.Errorf("fields %q", r.URL.Query().Get("fields"))
			}
			_, _ = w.Write([]byte(`{"key":"ESM-1","fields":{"summary":"Retry","status":{"name":"To Do"},"issuetype":{"name":"Bug"},
			 "description":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"desc"}]}]},
			 "comment":{"comments":[{"author":{"displayName":"Ana"},"created":"2026-12-01T10:00:00.000+0000",
			   "body":{"type":"doc","content":[{"type":"paragraph","content":[{"type":"text","text":"AC: retry 3 times"}]}]}}]},
			 "issuelinks":[{"type":{"inward":"is blocked by","outward":"blocks"},"inwardIssue":{"key":"ESM-9","fields":{"summary":"Queue","status":{"name":"Done"}}}}]}}`))
		case "/rest/api/3/issue/ESM-1/remotelink":
			_, _ = w.Write([]byte(`[{"relationship":"mentioned in","object":{"url":"https://acme.atlassian.net/wiki/x","title":"Retry spec"}}]`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := Factory{}.Jira(integration.Jira{Site: srv.URL, Email: "a@b"}, "tok")
	tk, err := c.Get(context.Background(), "ESM-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tk.Comments) != 1 || tk.Comments[0].Author != "Ana" || !strings.Contains(tk.Comments[0].Body, "retry 3 times") {
		t.Errorf("comments %+v", tk.Comments)
	}
	if len(tk.Links) != 2 || tk.Links[0].Relation != "is blocked by" || tk.Links[0].Key != "ESM-9" || tk.Links[1].Title != "Retry spec" {
		t.Errorf("links %+v", tk.Links)
	}
	md := tk.Markdown(tk.Comments[0].At)
	for _, want := range []string{"## Linked issues and pages", "- is blocked by: **ESM-9** Queue (Done)", "- mentioned in: Retry spec <https://acme.atlassian.net/wiki/x>",
		"## Comments (latest 1, oldest first)", "### Ana · 2026-12-01 10:00", "AC: retry 3 times"} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
}
