// Package session holds the Session entity (one coding-runtime run on a task)
// and the rules for process and activity state. Pure.
package session

import (
	"regexp"
	"time"
)

// Version is the schema version of sessions/<id>.yaml.
const Version = 1

// ProcessState is the lifecycle of the runtime process.
type ProcessState string

// Process states.
const (
	Starting  ProcessState = "starting"
	Running   ProcessState = "running"
	Exited    ProcessState = "exited"
	Crashed   ProcessState = "crashed"
	Suspended ProcessState = "suspended" // ended by Grimoire quitting/crashing; resumable
)

// Live reports whether the process state means a process should exist.
func (p ProcessState) Live() bool { return p == Starting || p == Running }

// Activity is what the runtime is doing, derived from hook events.
type Activity string

// Activity states.
const (
	Unknown        Activity = "unknown"
	Working        Activity = "working"
	Idle           Activity = "idle"
	NeedsAttention Activity = "needs-attention"
)

// Session is sessions/<id>.yaml.
type Session struct {
	Version        int          `yaml:"version"`
	ID             string       `yaml:"id"` // == runtime session id
	Task           string       `yaml:"task"`
	Runtime        string       `yaml:"runtime"`
	RuntimeVersion string       `yaml:"runtime_version,omitempty"`
	Cwd            string       `yaml:"cwd"`
	StartedAt      time.Time    `yaml:"started_at"`
	LastActivityAt *time.Time   `yaml:"last_activity_at"`
	EndedAt        *time.Time   `yaml:"ended_at"`
	ProcessState   ProcessState `yaml:"process_state"`
	ExitCode       *int         `yaml:"exit_code"`
	ResumedFrom    string       `yaml:"resumed_from,omitempty"`
}

var idPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidID reports whether id is a lowercase UUID (safe to use in paths).
func ValidID(id string) bool { return idPattern.MatchString(id) }

// Ended records the process end. killedByUs distinguishes a Grimoire-initiated
// terminate (exited) from an unexpected non-zero exit (crashed).
func (s *Session) Ended(at time.Time, code int, killedByUs bool) {
	s.EndedAt = &at
	s.ExitCode = &code
	switch {
	case killedByUs, code == 0:
		s.ProcessState = Exited
	default:
		s.ProcessState = Crashed
	}
}

// Suspend marks a session that was live when Grimoire quit or crashed.
func (s *Session) Suspend(at time.Time) {
	s.ProcessState = Suspended
	if s.EndedAt == nil {
		s.EndedAt = &at
	}
}

// Resumable reports whether the conversation can be resumed.
func (s Session) Resumable() bool {
	return !s.ProcessState.Live()
}

// EventKind is a runtime-neutral hook event.
type EventKind string

// Event kinds (adapters map runtime hook names onto these).
const (
	EventSessionStart EventKind = "session-start"
	EventPrompt       EventKind = "prompt"
	EventToolUse      EventKind = "tool-use"
	EventToolDone     EventKind = "tool-done"
	EventStop         EventKind = "stop"
	EventNotification EventKind = "notification"
	EventSessionEnd   EventKind = "session-end"
)

// Event is one hook event for a session.
type Event struct {
	SessionID string
	Kind      EventKind
	At        time.Time
	Detail    string // e.g. prompt text, tool name, notification message
}

// ActivityAfter returns the activity implied by an event, and false when the
// event doesn't change activity.
func ActivityAfter(k EventKind) (Activity, bool) {
	switch k {
	case EventPrompt, EventToolUse, EventToolDone:
		return Working, true
	case EventStop, EventSessionStart:
		return Idle, true
	case EventNotification:
		return NeedsAttention, true
	}
	return "", false
}
