package sessions_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTimelineAndLaunchInfo(t *testing.T) {
	ctx := context.Background()
	f := setup(t)
	tk, err := f.tasks.CreateManual(ctx, f.env, "Timeline", "")
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.m.Open(ctx, f.env, tk)
	if err != nil {
		t.Fatal(err)
	}
	waitScreen(t, f.m, id, "READY:new")
	if err := f.evs.Append(id, "prompt", []byte(`{"prompt":"hi"}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.evs.Append(id, "stop", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := f.m.Terminate(id); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tl, err := f.m.Timeline(ctx, f.env, tk.Key, 0)
		if err != nil {
			t.Fatal(err)
		}
		kinds = kinds[:0]
		for _, e := range tl {
			kinds = append(kinds, e.Kind)
		}
		if len(kinds) == 5 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got := strings.Join(kinds, ","); got != "task-created,session-started,prompt,stop,session-ended" {
		t.Errorf("timeline: %s", got)
	}
	if tl, _ := f.m.Timeline(ctx, f.env, tk.Key, 2); len(tl) != 2 || tl[1].Kind != "session-ended" {
		t.Errorf("limit: %+v", tl)
	}

	tk, _ = f.home.GetTask(f.env.Path, tk.Key)
	li, ok, err := f.m.LastLaunch(ctx, f.env, tk)
	if err != nil || !ok || li.Argv[0] != "/bin/sh" || li.Dir != tk.Worktree.Path {
		t.Fatalf("launch: %+v %v %v", li, ok, err)
	}
	for _, kv := range li.Env {
		if !strings.HasPrefix(kv, "GRIMOIRE_") {
			t.Errorf("non-Grimoire env recorded: %s", kv)
		}
	}
	if len(li.Env) != 5 {
		t.Errorf("env: %v", li.Env)
	}
	// GRIMOIRE_BIN is the binary from the hook command, so instructions can
	// run `grimoire workflow lint` without relying on PATH.
	if !slices.Contains(li.Env, "GRIMOIRE_BIN=/bin/true") {
		t.Errorf("no GRIMOIRE_BIN in %v", li.Env)
	}
}
