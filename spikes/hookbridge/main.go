// Command hookbridge is the M0 Spike B stand-in for `grimoire hook <event>`.
// It appends each Claude Code hook payload to $SPIKE_OUT/events.jsonl, saves the
// first payload of each event to $SPIKE_OUT/samples/<event>.json, and gates
// `/grimoire:implement-plan` prompts unless $SPIKE_OUT/approved exists.
//
// Throwaway code.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	t0 := time.Now()
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: hookbridge <event>")
		os.Exit(1)
	}
	event := os.Args[1]
	out := os.Getenv("SPIKE_OUT")
	if out == "" {
		os.Exit(0) // never block Claude because of our own misconfiguration
	}
	raw, _ := io.ReadAll(os.Stdin)

	_ = os.MkdirAll(filepath.Join(out, "samples"), 0o755)
	sample := filepath.Join(out, "samples", event+".json")
	if _, err := os.Stat(sample); os.IsNotExist(err) {
		var pretty bytes.Buffer
		if json.Indent(&pretty, raw, "", "  ") == nil {
			_ = os.WriteFile(sample, pretty.Bytes(), 0o644)
		} else {
			_ = os.WriteFile(sample, raw, 0o644)
		}
	}

	blocked := false
	reason := ""
	if event == "prompt" {
		var p struct {
			Prompt string `json:"prompt"`
		}
		_ = json.Unmarshal(raw, &p)
		if strings.HasPrefix(strings.TrimSpace(p.Prompt), "/grimoire:implement-plan") {
			if _, err := os.Stat(filepath.Join(out, "approved")); err != nil {
				blocked = true
				reason = "Plan not approved yet. Approve it in Grimoire → Plan tab."
			}
		}
	}

	line, _ := json.Marshal(map[string]any{
		"ts":      time.Now().UTC().Format(time.RFC3339Nano),
		"event":   event,
		"blocked": blocked,
		"took_us": time.Since(t0).Microseconds(),
		"payload": json.RawMessage(orNull(raw)),
	})
	f, err := os.OpenFile(filepath.Join(out, "events.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err == nil {
		_, _ = f.Write(append(line, '\n'))
		_ = f.Close()
	}

	if blocked {
		fmt.Fprintln(os.Stderr, reason)
		os.Exit(2) // exit 2 on UserPromptSubmit = block prompt, stderr shown to user
	}
}

func orNull(b []byte) []byte {
	if json.Valid(b) {
		return b
	}
	return []byte("null")
}
