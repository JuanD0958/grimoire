package linear

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/ports"
)

func fake(t *testing.T, handle func(query string, vars map[string]any) (int, string)) ports.Tracker {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "lin_api_good" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"errors":[{"message":"Authentication required, not authenticated","extensions":{"code":"AUTHENTICATION_ERROR","type":"authentication error"}}]}`)
			return
		}
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		code, body := handle(req.Query, req.Variables)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return Factory{Endpoint: srv.URL}.Linear(integration.Linear{ID: "personal"}, "lin_api_good")
}

const issues = `{"data":{"viewer":{"assignedIssues":{"nodes":[
 {"identifier":"ENG-2","title":"Low thing","url":"https://linear.app/x/issue/ENG-2","priority":4,"priorityLabel":"Low","updatedAt":"2026-12-01T10:00:00.000Z","state":{"name":"Todo","type":"unstarted"},"team":{"key":"ENG"},"labels":{"nodes":[]}},
 {"identifier":"ENG-1","title":"Crash on save","url":"https://linear.app/x/issue/ENG-1","branchName":"juan/eng-1-crash-on-save","priority":1,"priorityLabel":"Urgent","updatedAt":"2026-12-02T10:00:00.000Z","state":{"name":"In Progress","type":"started"},"team":{"key":"ENG"},"assignee":{"name":"Juan"},"labels":{"nodes":[{"name":"backend"},{"name":"Bug"}]}},
 {"identifier":"ENG-3","title":"No prio","url":"u","priority":0,"priorityLabel":"No priority","updatedAt":"2026-12-03T10:00:00.000Z","state":{"name":"Backlog","type":"backlog"},"team":{"key":"ENG"},"labels":{"nodes":[{"name":"Feature"}]}}
]}}}}`

func TestListAssignedAndGet(t *testing.T) {
	var gotVars map[string]any
	tr := fake(t, func(q string, vars map[string]any) (int, string) {
		switch {
		case strings.Contains(q, "assignedIssues"):
			gotVars = vars
			return 200, issues
		case strings.Contains(q, "issue(id"):
			if vars["id"] == "ENG-404" {
				return 200, `{"data":{"issue":null},"errors":[{"message":"Entity not found: Issue","extensions":{"code":"ENTITY_NOT_FOUND"}}]}`
			}
			return 200, `{"data":{"issue":{"identifier":"ENG-1","title":"Crash on save","branchName":"juan/eng-1-crash-on-save","description":"## Steps\n1. save","priority":1,"priorityLabel":"Urgent","state":{"name":"In Progress","type":"started"},"team":{"key":"ENG"},"labels":{"nodes":[{"name":"Bug"}]},
			 "comments":{"nodes":[{"body":"second","createdAt":"2026-12-02T10:00:00.000Z","user":{"name":"Bo"}},{"body":"first","createdAt":"2026-12-01T10:00:00.000Z","user":{"name":"Ana"}}]},
			 "relations":{"nodes":[{"type":"blocks","relatedIssue":{"identifier":"ENG-7","title":"Deploy","url":"u7","state":{"name":"Todo"}}}]},
			 "inverseRelations":{"nodes":[{"type":"related","issue":{"identifier":"ENG-3","title":"Spec","url":"u3","state":{"name":"Done"}}}]},
			 "attachments":{"nodes":[{"title":"Design doc","url":"https://notion.so/x"}]}}}}`
		case strings.Contains(q, "viewer { name"):
			return 200, `{"data":{"viewer":{"name":"Juan H","email":"j@x"}}}`
		case strings.Contains(q, "teams"):
			return 200, `{"data":{"teams":{"nodes":[{"key":"OPS","name":"Ops"},{"key":"ENG","name":"Engineering"}]}}}`
		}
		return 400, `{"errors":[{"message":"unexpected"}]}`
	})
	ctx := context.Background()
	if who, err := tr.Test(ctx); err != nil || who != "Juan H" {
		t.Fatalf("test: %q %v", who, err)
	}
	ts, err := tr.ListAssigned(ctx, ports.TicketQuery{Projects: []string{"ENG"}})
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, tk := range ts {
		keys = append(keys, tk.Key)
	}
	if strings.Join(keys, ",") != "ENG-1,ENG-2,ENG-3" {
		t.Errorf("order %v", keys)
	}
	crash := ts[0]
	if crash.Type != "Bug" || crash.Priority != "Urgent" || crash.Assignee != "Juan" || crash.Source != "linear" || crash.Status != "In Progress" || crash.Updated.IsZero() {
		t.Errorf("mapping %+v", crash)
	}
	if crash.Branch != "juan/eng-1-crash-on-save" || ts[1].Branch != "" {
		t.Errorf("branch %q / %q", crash.Branch, ts[1].Branch)
	}
	if ts[2].Priority != "" || ts[2].Type != "Feature" {
		t.Errorf("no-prio mapping %+v", ts[2])
	}
	f, _ := json.Marshal(gotVars["filter"])
	if !strings.Contains(string(f), `"nin":["completed","canceled"]`) || !strings.Contains(string(f), `"in":["ENG"]`) {
		t.Errorf("filter %s", f)
	}
	got, err := tr.Get(ctx, "ENG-1", nil)
	if err != nil || !strings.Contains(got.Description, "## Steps") || got.Branch != "juan/eng-1-crash-on-save" {
		t.Errorf("get %+v %v", got, err)
	}
	if len(got.Comments) != 2 || got.Comments[0].Body != "first" || got.Comments[0].Author != "Ana" {
		t.Errorf("comments %+v", got.Comments)
	}
	if len(got.Links) != 3 || got.Links[0].Relation != "blocks" || got.Links[1].Relation != "relates to" || got.Links[2].URL != "https://notion.so/x" {
		t.Errorf("links %+v", got.Links)
	}
	if _, err := tr.Get(ctx, "ENG-404", nil); !errors.Is(err, ports.ErrTicketNotFound) {
		t.Errorf("not found: %v", err)
	}
	ps, err := tr.Projects(ctx)
	if err != nil || len(ps) != 2 || ps[0].Key != "ENG" {
		t.Errorf("projects %+v %v", ps, err)
	}
}

func TestBadKeyIsUnauthorized(t *testing.T) {
	tr := fake(t, nil)
	bad := Factory{Endpoint: tr.(*Client).endpoint}.Linear(integration.Linear{}, "lin_api_bad")
	if _, err := bad.Test(context.Background()); !errors.Is(err, ports.ErrUnauthorized) {
		t.Errorf("err %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	tr := Factory{Endpoint: "http://127.0.0.1:1"}.Linear(integration.Linear{}, "k")
	if _, err := tr.Test(context.Background()); !errors.Is(err, ports.ErrUnavailable) {
		t.Errorf("err %v", err)
	}
}
