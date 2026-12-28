// Package tickets lists and fetches tracker tickets for an environment, with
// a short-lived cache that doubles as the offline/stale fallback.
package tickets

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/ticket"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// TTL is how long a fetched ticket list is fresh.
const TTL = 2 * time.Minute

// ErrNotConfigured means the environment has no ticket source bound.
var ErrNotConfigured = errors.New("no ticket source configured for this environment")

// ErrNoGitHubOrigin means a GitHub source was chosen for an environment whose
// origin remote isn't a github.com repository.
var ErrNoGitHubOrigin = errors.New("GitHub Issues needs an origin remote on github.com")

// RemoteReader reads a git remote's URL, "" when the remote doesn't exist
// (ports.Git satisfies it).
type RemoteReader interface {
	RemoteURL(ctx context.Context, repo, name string) (string, error)
}

// TrackerResolver turns a ticket source ("jira:work") into a client.
type TrackerResolver interface {
	Tracker(source string) (ports.Tracker, error)
}

// Service implements ticket use cases.
type Service struct {
	projects ports.EnvironmentStore
	trackers TrackerResolver
	cache    ports.TicketCache
	remotes  RemoteReader
	now      func() time.Time
}

// New builds a Service. remotes may be nil (no GitHub binding then).
func New(projects ports.EnvironmentStore, trackers TrackerResolver, cache ports.TicketCache, remotes RemoteReader, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{projects: projects, trackers: trackers, cache: cache, remotes: remotes, now: now}
}

func isGitHub(source string) bool {
	kind, _, _ := integration.ParseTicketSource(source)
	return kind == "github"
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
		k = strings.TrimSpace(k)
		if !isGitHub(source) { // GitHub owner/repo keeps its case
			k = strings.ToUpper(k)
		}
		if k != "" {
			clean = append(clean, k)
		}
	}
	sort.Strings(clean)
	p.Tickets.Projects = clean
	return s.projects.SaveProject(env.Path, p)
}

// AvailableProjects lists the tracker's projects for a source, marking the
// ones to start selected: those already bound to this source. A GitHub
// source has exactly one, the environment's origin repository, always
// selected (a repository bound before the origin changed is not offered).
func (s *Service) AvailableProjects(ctx context.Context, env environment.Environment, source string) ([]ports.TrackerProject, error) {
	if isGitHub(source) {
		repo, err := s.originRepo(ctx, env)
		if err != nil {
			return nil, err
		}
		return []ports.TrackerProject{{Key: repo, Name: "origin remote", Selected: true}}, nil
	}
	t, err := s.trackers.Tracker(source)
	if err != nil {
		return nil, err
	}
	ps, err := t.Projects(ctx)
	if err != nil {
		return nil, err
	}
	if b, err := s.Binding(env); err == nil && b.Source == source {
		for i := range ps {
			ps[i].Selected = slices.Contains(b.Projects, ps[i].Key)
		}
		// Keep bound projects the tracker no longer lists (archived, no
		// access, past a listing cap) so saving the picker doesn't drop them.
		for _, k := range b.Projects {
			if !slices.ContainsFunc(ps, func(p ports.TrackerProject) bool { return p.Key == k }) {
				ps = append(ps, ports.TrackerProject{Key: k, Name: "(not listed by the tracker)", Selected: true})
			}
		}
	}
	return ps, nil
}

// AutoBind binds an environment that has no ticket source yet to source
// when the choice is fixed: a GitHub source always uses the origin
// repository. It reports whether it bound; false means the user should pick
// projects.
func (s *Service) AutoBind(ctx context.Context, env environment.Environment, source string) (bool, error) {
	if !isGitHub(source) {
		return false, nil
	}
	b, err := s.Binding(env)
	if err != nil || b.Source != "" {
		return false, err
	}
	repo, err := s.originRepo(ctx, env)
	if err != nil {
		return false, err
	}
	return true, s.Bind(env, source, []string{repo})
}

// originRepo returns owner/repo of the environment's github.com origin.
func (s *Service) originRepo(ctx context.Context, env environment.Environment) (string, error) {
	if s.remotes == nil {
		return "", ErrNoGitHubOrigin
	}
	u, err := s.remotes.RemoteURL(ctx, env.Path, "origin")
	if err != nil {
		return "", fmt.Errorf("reading the origin remote: %w", err)
	}
	repo, ok := integration.ParseGitHubRemote(u)
	if !ok {
		return "", ErrNoGitHubOrigin
	}
	return repo, nil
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
		got, err = listMineFirst(ctx, tr, b)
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

// listLimit caps each tracker query.
const listLimit = 200

// listMineFirst returns the viewer's own unfinished tickets followed by
// everyone else's. The tracker caps and orders each query, so in a large
// project a single "all assignees" query can push the viewer's own tickets
// past the cap; fetching theirs separately guarantees they are listed.
func listMineFirst(ctx context.Context, tr ports.Tracker, b Binding) ([]ticket.Ticket, error) {
	q := ports.TicketQuery{Projects: b.Projects, Extra: b.JQLExtra, Limit: listLimit}
	mine, err := tr.ListAssigned(ctx, q)
	if err != nil {
		return nil, err
	}
	q.AllAssignees = true
	all, err := tr.ListAssigned(ctx, q)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(mine))
	out := make([]ticket.Ticket, 0, len(mine)+len(all))
	for _, t := range mine {
		seen[t.Key] = true
		out = append(out, t)
	}
	for _, t := range all {
		if !seen[t.Key] {
			seen[t.Key] = true
			out = append(out, t)
		}
	}
	return out, nil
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
	return tr.Get(ctx, key, b.Projects)
}
