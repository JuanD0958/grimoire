package sessions

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/environment"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
)

// record appends a Grimoire action to the task's activity log (best effort).
func (m *Manager) record(env environment.Environment, key string, kind task.ActivityKind, detail string) {
	e := task.ActivityEntry{At: m.d.Now().UTC(), Kind: kind, Detail: detail}
	if err := m.d.Tasks.AppendActivity(env.Path, key, e); err != nil {
		m.d.Log.Warn("activity", "task", key, "err", err)
	}
}

// TimelineEntry is one line of the Activity tab: a hook event from a
// session, or a Grimoire action.
type TimelineEntry struct {
	At        time.Time
	Grimoire  bool // a Grimoire action (else a runtime hook event)
	Kind      string
	Detail    string
	SessionID string
}

// Timeline merges the task's activity log with every one of its sessions'
// hook events, oldest first, keeping the last limit entries (0 = all).
// Tool-done events are dropped: tool-use already names the tool.
func (m *Manager) Timeline(ctx context.Context, env environment.Environment, key string, limit int) ([]TimelineEntry, error) {
	acts, err := m.d.Tasks.ReadActivity(env.Path, key)
	if err != nil {
		return nil, err
	}
	var out []TimelineEntry
	for _, a := range acts {
		out = append(out, TimelineEntry{At: a.At, Grimoire: true, Kind: string(a.Kind), Detail: a.Detail})
	}
	ss, err := m.d.Sessions.ListSessions(env.Path, key)
	if err != nil {
		return nil, err
	}
	for _, s := range ss {
		lines, err := m.d.Events.ReadAll(s.ID)
		if err != nil {
			m.d.Log.Warn("timeline", "id", s.ID, "err", err)
			continue
		}
		for _, line := range lines {
			ev, ok := m.d.Runtime.ParseHookEvent(line.Hook, line.Payload)
			if !ok || ev.Kind == session.EventToolDone {
				continue
			}
			out = append(out, TimelineEntry{At: line.At, Kind: string(ev.Kind), Detail: ev.Detail, SessionID: s.ID})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

// LastLaunch returns how the task's most recent session was launched.
func (m *Manager) LastLaunch(ctx context.Context, env environment.Environment, t task.Task) (LaunchInfo, bool, error) {
	if t.LastSession == "" {
		return LaunchInfo{}, false, nil
	}
	data, err := m.d.Events.ReadFile(t.LastSession, LaunchFile)
	if errors.Is(err, fs.ErrNotExist) {
		return LaunchInfo{}, false, nil
	}
	if err != nil {
		return LaunchInfo{}, false, err
	}
	var li LaunchInfo
	if err := json.Unmarshal(data, &li); err != nil {
		return LaunchInfo{}, false, err
	}
	return li, true, nil
}
