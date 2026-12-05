package session

import (
	"testing"
	"time"
)

func TestEnded(t *testing.T) {
	now := time.Now()
	cases := []struct {
		code   int
		killed bool
		want   ProcessState
	}{
		{0, false, Exited},
		{1, false, Crashed},
		{-1, true, Exited},
		{143, true, Exited},
	}
	for _, c := range cases {
		s := Session{ProcessState: Running}
		s.Ended(now, c.code, c.killed)
		if s.ProcessState != c.want || *s.ExitCode != c.code || s.EndedAt == nil {
			t.Errorf("Ended(%d,%v) = %+v", c.code, c.killed, s)
		}
		if !s.Resumable() {
			t.Error("ended session must be resumable")
		}
	}
	s := Session{ProcessState: Running}
	s.Suspend(now)
	if s.ProcessState != Suspended || !s.Resumable() {
		t.Errorf("suspend: %+v", s)
	}
}

func TestActivityAfter(t *testing.T) {
	cases := map[EventKind]Activity{
		EventPrompt: Working, EventToolUse: Working, EventToolDone: Working,
		EventStop: Idle, EventSessionStart: Idle, EventNotification: NeedsAttention,
	}
	for k, want := range cases {
		if got, ok := ActivityAfter(k); !ok || got != want {
			t.Errorf("%s → %s,%v", k, got, ok)
		}
	}
	if _, ok := ActivityAfter(EventSessionEnd); ok {
		t.Error("session-end must not change activity")
	}
}

func TestValidID(t *testing.T) {
	if !ValidID("6f1c4b2a-1234-4abc-8def-0123456789ab") || ValidID("../etc") || ValidID("6F1C4B2A-1234-4ABC-8DEF-0123456789AB") {
		t.Error("ValidID")
	}
}
