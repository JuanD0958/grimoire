package fsstore

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/ports"
)

// EventLog implements ports.EventLog over
// ~/.grimoire/runtime/sessions/<id>/events.jsonl.
type EventLog struct {
	root    string // ~/.grimoire/runtime/sessions
	mu      sync.Mutex
	offsets map[string]int64
}

var _ ports.EventLog = (*EventLog)(nil)

// Events returns the event log rooted in this Home.
func (h *Home) Events() *EventLog {
	return &EventLog{root: filepath.Join(h.Root, "runtime", "sessions"), offsets: map[string]int64{}}
}

// RuntimeDir implements ports.EventLog.
func (l *EventLog) RuntimeDir(id string) (string, error) {
	if !session.ValidID(id) {
		return "", fmt.Errorf("invalid session id %q", id)
	}
	dir, err := SafeJoin(l.root, id)
	if err != nil {
		return "", err
	}
	return dir, os.MkdirAll(dir, 0o700)
}

type hookRecord struct {
	TS      string          `json:"ts"`
	Hook    string          `json:"hook"`
	Payload json.RawMessage `json:"payload"`
}

// Append records one hook invocation. Used by the `grimoire hook` bridge,
// which must stay fast and offline (security S10).
func (l *EventLog) Append(id, hook string, payload []byte) error {
	dir, err := l.RuntimeDir(id)
	if err != nil {
		return err
	}
	if !json.Valid(payload) {
		payload = []byte("null")
	}
	line, err := json.Marshal(hookRecord{TS: time.Now().UTC().Format(time.RFC3339Nano), Hook: hook, Payload: payload})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// ReadNew implements ports.EventLog. Only complete lines are returned; a
// partially written last line is picked up on the next call.
func (l *EventLog) ReadNew(id string) ([]ports.HookLine, error) {
	if !session.ValidID(id) {
		return nil, fmt.Errorf("invalid session id %q", id)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.Open(filepath.Join(l.root, id, "events.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	off := l.offsets[id]
	if st, err := f.Stat(); err != nil || st.Size() <= off {
		return nil, err
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		return nil, nil
	}
	l.offsets[id] = off + int64(end) + 1
	return parseLines(data[:end]), nil
}

func parseLines(data []byte) []ports.HookLine {
	var out []ports.HookLine
	for _, raw := range bytes.Split(data, []byte{'\n'}) {
		var r hookRecord
		if len(raw) > 0 && json.Unmarshal(raw, &r) == nil {
			at, _ := time.Parse(time.RFC3339Nano, r.TS)
			out = append(out, ports.HookLine{At: at, Hook: r.Hook, Payload: r.Payload})
		}
	}
	return out
}

// ReadAll implements ports.EventLog (complete lines only).
func (l *EventLog) ReadAll(id string) ([]ports.HookLine, error) {
	data, err := l.ReadFile(id, "events.jsonl")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	end := bytes.LastIndexByte(data, '\n')
	if end < 0 {
		return nil, nil
	}
	return parseLines(data[:end]), nil
}

// WriteFile implements ports.EventLog (e.g. gates.json for the hook bridge).
func (l *EventLog) WriteFile(id, name string, data []byte) error {
	dir, err := l.RuntimeDir(id)
	if err != nil {
		return err
	}
	p, err := SafeJoin(dir, name)
	if err != nil {
		return err
	}
	return WriteFileAtomic(p, data, 0o600)
}

// ReadFile reads a file from a session's runtime dir (used by the hook bridge).
func (l *EventLog) ReadFile(id, name string) ([]byte, error) {
	if !session.ValidID(id) {
		return nil, fmt.Errorf("invalid session id %q", id)
	}
	p, err := SafeJoin(l.root, id, name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// SkipExisting moves the read offset to the end of the file, so a resumed
// session doesn't replay old events.
func (l *EventLog) SkipExisting(id string) {
	if !session.ValidID(id) {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if st, err := os.Stat(filepath.Join(l.root, id, "events.jsonl")); err == nil {
		l.offsets[id] = st.Size()
	}
}
