package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/tui"
)

func jumpTask(key string) task.Task {
	return task.Task{Key: key, Title: "Task " + key, Worktree: task.Worktree{Branch: "task/" + key}}
}

func attentionView(id, key string) sessions.View {
	return sessions.View{ID: id, EnvID: "esm-api", TaskKey: key, TaskTitle: "Task " + key, Branch: "br-" + key,
		State: session.Running, Activity: session.NeedsAttention, Live: true}
}

func jumpEvidence(ids ...string) []workflow.EvidenceRequest {
	var out []workflow.EvidenceRequest
	for _, id := range ids {
		out = append(out, workflow.EvidenceRequest{ID: id, Status: "open", Title: "request " + id})
	}
	return out
}

// jumpFrame starts the model, waits for the header count `ready`, plays the
// steps ("g" jumps; "nav" leaves TERM mode) and returns the final frame.
func jumpFrame(t *testing.T, fs *fakeSessions, wf *fakeWorkflows, ready, until string, steps ...string) string {
	t.Helper()
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, ready)
	for _, s := range steps {
		if s == "nav" {
			tm.Send(tea.KeyPressMsg{Code: ']', Mod: tea.ModCtrl})
			tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
			continue
		}
		tm.Type(s)
	}
	if until != "" {
		waitAll(t, tm, until)
	}
	return finalFrame(t, tm)
}

func requireAll(t *testing.T, frame string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(frame, w) {
			t.Errorf("frame lacks %q:\n%s", w, frame)
		}
	}
}

// R1.S3, R2.S1: two waiting tasks, the key opens each task's Plan tab in order.
// The evidence titles share no characters, so each switch repaints the whole word
// (teatest streams only changed cells).
func TestJumpTwoWaitingTasks(t *testing.T) {
	fs := newFakeSessions()
	fs.tasks = []task.Task{jumpTask("LOCAL-1"), jumpTask("LOCAL-2")}
	wf := newFakeWorkflows()
	wf.evidence = map[string][]workflow.EvidenceRequest{
		"LOCAL-1": {{ID: "E1", Status: "open", Title: "aaaa"}},
		"LOCAL-2": {{ID: "E1", Status: "open", Title: "zzzz"}},
	}
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "waiting for you: E1")
	tm.Type("g")
	waitAll(t, tm, "Waiting for you (1)", "aaaa")
	tm.Type("g")
	waitAll(t, tm, "zzzz")
	tm.Type("g") // wraps to the first task
	waitAll(t, tm, "aaaa")
	frame := finalFrame(t, tm)
	requireAll(t, frame, "◆ 2")
	assertFrame(t, frame, 140, 44)
}

// R1.S1, R1.S6, R2.S1: sessions first, then tasks; the attached session is not counted.
func TestJumpSessionsThenTask(t *testing.T) {
	mk := func() (*fakeSessions, *fakeWorkflows) {
		fs := newFakeSessions()
		fs.tasks = []task.Task{jumpTask("LOCAL-1"), jumpTask("LOCAL-2"), jumpTask("LOCAL-3")}
		fs.views = []sessions.View{
			attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1"),
			attentionView("bbbbbbbb-0000-4000-8000-000000000002", "LOCAL-2"),
		}
		wf := newFakeWorkflows()
		wf.evidence = map[string][]workflow.EvidenceRequest{"LOCAL-3": jumpEvidence("E1")}
		return fs, wf
	}
	for _, c := range []struct {
		name  string
		steps []string
		until string
		want  []string
	}{
		{"first is session 1", []string{"g"}, "", []string{"fake pty for aaaaaaaa", "TERM", "◆ 2"}},
		{"second is session 2", []string{"g", "nav", "g"}, "", []string{"fake pty for bbbbbbbb", "TERM", "◆ 2"}},
		{"third is the task", []string{"g", "nav", "g", "nav", "g"}, "Waiting for you (1)", []string{"Waiting for you (1)", "NAV"}},
		{"then back to session 1", []string{"g", "nav", "g", "nav", "g", "g"}, "", []string{"fake pty for aaaaaaaa", "TERM"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fs, wf := mk()
			requireAll(t, jumpFrame(t, fs, wf, "waiting for you: E1", c.until, c.steps...), c.want...)
		})
	}
}

// R1.S4: a task with a session needing attention and open evidence is one target, the terminal.
func TestJumpTerminalFirst(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	wf := newFakeWorkflows()
	wf.evidence = map[string][]workflow.EvidenceRequest{"LOCAL-1": jumpEvidence("E1")}
	requireAll(t, jumpFrame(t, fs, wf, "waiting for you: E1", "", "g"), "fake pty for aaaaaaaa", "TERM")
}

// R1.S5, R3.S1: nothing waiting, or only the attached session: a notice, no jump.
func TestJumpNothingWaiting(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "LOCAL-1")
	tm.Type("g")
	waitAll(t, tm, "nothing needs you")
	frame := finalFrame(t, tm)
	if containsAny(frame, "◆ 0", "TERM") {
		t.Errorf("unexpected jump or count:\n%s", frame)
	}
}

// R3.S2: in TERM mode g goes to the session.
func TestJumpKeyInTermReachesSession(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	tm := teatest.NewTestModel(t, newModel2(fs), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "◆ 1")
	tm.Type("g") // attaches in TERM mode
	waitAll(t, tm, "TERM")
	tm.Type("g")
	_ = finalFrame(t, tm)
	if got := fs.typed(); got != "g" {
		t.Errorf("session received %q, want %q", got, "g")
	}
}

// R3.S3: the Tickets filter input keeps its keys.
func TestJumpKeyInFilterTypesText(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	tm := teatest.NewTestModel(t, newModel2(fs), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "◆ 1")
	tm.Type("/g")
	frame := finalFrame(t, tm)
	if containsAny(frame, "TERM", "nothing needs you") {
		t.Errorf("filter key was treated as a jump:\n%s", frame)
	}
	requireAll(t, frame, "/ g") // the filter input shows the typed g
}

// R4.S2, R4.S3: g keeps meaning "top" on a reader tab with workspace focus.
func TestJumpShadowedOnReaderTab(t *testing.T) {
	fs := newFakeSessions()
	fs.tasks = []task.Task{jumpTask("LOCAL-1"), jumpTask("LOCAL-2")}
	wf := newFakeWorkflows()
	wf.evidence = map[string][]workflow.EvidenceRequest{"LOCAL-2": jumpEvidence("E1")}
	tm := teatest.NewTestModel(t, newModelWF(registered(), fs, newFakeTickets(), &fakeIntegrations{}, wf), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "◆ 1")
	tm.Type("jjC") // LOCAL-1, Context tab, workspace focus
	tm.Type("g")
	frame := finalFrame(t, tm)
	if containsAny(frame, "TERM", "Waiting for you") {
		t.Errorf("g jumped from a reader tab:\n%s", frame)
	}
	requireAll(t, frame, "g/G ends") // the reader tab kept workspace focus, where g means top
}

func newModel2(fs *fakeSessions) *tui.Model { return newModelWith(registered(), fs) }

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// R2.S2, R2.S4: no count when nothing waits; the count survives a narrow header.
func TestJumpCountHiddenAndNarrow(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "LOCAL-1")
	if frame := finalFrame(t, tm); strings.Contains(frame, "◆ 0") || strings.Contains(strings.SplitN(frame, "\n", 2)[0], "◆") {
		t.Errorf("header shows a count with nothing waiting:\n%s", frame)
	}
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	tm = teatest.NewTestModel(t, newModel2(fs), teatest.WithInitialTermSize(70, 30))
	waitAll(t, tm, "◆ 1")
	frame := finalFrame(t, tm)
	if !strings.Contains(strings.SplitN(frame, "\n", 2)[0], "◆ 1") {
		t.Errorf("count missing from a narrow header:\n%s", frame)
	}
}

// R1.S5: only the attached session needs attention: a notice, no second jump.
func TestJumpAttachedOnlyIsSkipped(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	frame := jumpFrame(t, fs, newFakeWorkflows(), "◆ 1", "nothing needs you", "g", "nav", "g")
	requireAll(t, frame, "nothing needs you", "NAV")
}

// R3.S3: a modal keeps its keys.
func TestJumpKeyInModalDoesNotJump(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	tm := teatest.NewTestModel(t, newModel2(fs), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "◆ 1")
	tm.Type("?g")
	frame := finalFrame(t, tm)
	if containsAny(frame, "fake pty", "nothing needs you") || !strings.Contains(frame, "esc close") {
		t.Errorf("g acted while the help modal was open:\n%s", frame)
	}
}

// R4.S3: from a reader tab with sidebar focus, g jumps.
func TestJumpFromReaderTabSidebarFocus(t *testing.T) {
	fs := newFakeSessions()
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	tm := teatest.NewTestModel(t, newModel2(fs), teatest.WithInitialTermSize(140, 44))
	waitAll(t, tm, "◆ 1")
	tm.Type("A")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyTab}) // sidebar focus
	tm.Type("g")
	requireAll(t, finalFrame(t, tm), "fake pty for aaaaaaaa", "TERM")
}

// A task jump that leaves the attached session says how to get back.
func TestJumpTaskDetachNotice(t *testing.T) {
	fs := newFakeSessions()
	fs.tasks = []task.Task{jumpTask("LOCAL-1"), jumpTask("LOCAL-3")}
	fs.views = []sessions.View{attentionView("aaaaaaaa-0000-4000-8000-000000000001", "LOCAL-1")}
	wf := newFakeWorkflows()
	wf.evidence = map[string][]workflow.EvidenceRequest{"LOCAL-3": jumpEvidence("E1")}
	frame := jumpFrame(t, fs, wf, "waiting for you: E1", "w switches back", "g", "nav", "g")
	requireAll(t, frame, "LOCAL-3 needs you", "Waiting for you (1)")
}
