// Package tickets lists and fetches tracker tickets for an environment, with
// a short-lived cache that doubles as the offline/stale fallback.
package tickets

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// TTL is how long a fetched ticket list is fresh.
const TTL = 2 * time.Minute

// ErrNotConfigured means the environment has no ticket source bound.
var ErrNotConfigured = errors.New("no ticket source configured for this environment")

// TrackerResolver turns a ticket source ("jira:work") into a client.
type TrackerResolver interface {
	Tracker(source string) (ports.Tracker, error)
}

// Service implements ticket use cases.
type Service struct {
	projects ports.EnvironmentStore
	trackers TrackerResolver
	cache    ports.TicketCache
	now      func() time.Time
}

// New builds a Service.
func New(projects ports.EnvironmentStore, trackers TrackerResolver, cache ports.TicketCache, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{projects: projects, trackers: trackers, cache: cache, now: now}
}

// List is the result of listing assigned tickets.
type List struct {
	Tickets   []ticket.Ticket
	FetchedAt time.Time
	Stale     bool  // showing cached data because the fetch failed
	Err       error // the fetch error, if any (ErrNotConfigured, ports.ErrUnauthorized…)
	Source    string
	Projects  []string
}

// Binding is the environment's ticket source configuration.
type Binding struct {
	Source   string
	Projects []string
	JQLExtra string
}

// Binding returns project.yaml's tickets section.
func (s *Service) Binding(env environment.Environment) (Binding, error) {
	p, err := s.projects.LoadProject(env.Path)
	if err != nil {
		return Binding{}, err
	}
	return Binding{Source: p.Tickets.Source, Projects: p.Tickets.Projects, JQLExtra: p.Tickets.JQLExtra}, nil
}

// Bind sets the environment's ticket source and tracker projects.
func (s *Service) Bind(env environment.Environment, source string, projects []string) error {
	p, err := s.projects.LoadProject(env.Path)
	if err != nil {
		return err
	}
	p.Tickets.Source = source
	clean := []string{}
	for _, k := range projects {
		if k = strings.ToUpper(strings.TrimSpace(k)); k != "" {
			clean = append(clean, k)
		}
	}
	sort.Strings(clean)
	p.Tickets.Projects = clean
	return s.projects.SaveProject(env.Path, p)
}

// AvailableProjects lists the tracker's projects for a source.
func (s *Service) AvailableProjects(ctx context.Context, source string) ([]ports.TrackerProject, error) {
	t, err := s.trackers.Tracker(source)
	if err != nil {
		return nil, err
	}
	return t.Projects(ctx)
}

func cacheKey(b Binding) string {
	return b.Source + "|" + strings.Join(b.Projects, ",") + "|" + b.JQLExtra
}

// Assigned returns the environment's assigned, not-done tickets. A fresh
// cache (< TTL) is used unless force is set; if the fetch fails the cache is
// returned marked stale, with the error.
func (s *Service) Assigned(ctx context.Context, env environment.Environment, force bool) List {
	b, err := s.Binding(env)
	if err != nil {
		return List{Err: err}
	}
	if b.Source == "" || len(b.Projects) == 0 {
		return List{Err: ErrNotConfigured, Source: b.Source, Projects: b.Projects}
	}
	key := cacheKey(b)
	cached, at, ok := s.cache.LoadTickets(key)
	if ok && !force && s.now().Sub(at) < TTL {
		return List{Tickets: cached, FetchedAt: at, Source: b.Source, Projects: b.Projects}
	}
	list := List{Source: b.Source, Projects: b.Projects}
	tr, err := s.trackers.Tracker(b.Source)
	if err == nil {
		var got []ticket.Ticket
		got, err = tr.ListAssigned(ctx, ports.TicketQuery{Projects: b.Projects, Extra: b.JQLExtra, Limit: 200})
		if err == nil {
			open := got[:0]
			for _, t := range got {
				if !t.StatusDone {
					open = append(open, t)
				}
			}
			now := s.now().UTC()
			_ = s.cache.SaveTickets(key, open, now)
			list.Tickets, list.FetchedAt = open, now
			return list
		}
	}
	list.Err = err
	if ok {
		list.Tickets, list.FetchedAt, list.Stale = cached, at, true
	}
	return list
}

// Get fetches one ticket with its description.
func (s *Service) Get(ctx context.Context, env environment.Environment, key string) (ticket.Ticket, error) {
	b, err := s.Binding(env)
	if err != nil {
		return ticket.Ticket{}, err
	}
	if b.Source == "" {
		return ticket.Ticket{}, ErrNotConfigured
	}
	tr, err := s.trackers.Tracker(b.Source)
	if err != nil {
		return ticket.Ticket{}, err
	}
	return tr.Get(ctx, key)
}
