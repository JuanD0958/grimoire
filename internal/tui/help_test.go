package tui_test

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/golden"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

// openHelp starts the TUI at 120x50, runs setup keys, opens ? and returns the frame.
func openHelp(t *testing.T, setup func(tm *teatest.TestModel)) string {
	t.Helper()
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(120, 50))
	waitFor(t, tm, "esm-api")
	if setup != nil {
		setup(tm)
	}
	tm.Type("?")
	waitFor(t, tm, "Keys · Global")
	return finalFrame(t, tm)
}

// R3.S1, R4.S6: Tickets help lists the context first, then Global.
func TestHelpTicketsContextFirst(t *testing.T) {
	frame := openHelp(t, nil)
	ctx, glob := strings.Index(frame, "Keys · Tickets"), strings.Index(frame, "Keys · Global")
	if ctx < 0 || glob < 0 || ctx > glob {
		t.Fatalf("want Tickets section before Global (%d, %d):\n%s", ctx, glob, frame)
	}
	if !strings.Contains(frame, "filter tickets") {
		t.Errorf("Tickets help lacks the / filter:\n%s", frame)
	}
}

// R4.S1: Settings help describes d and r as acting on the integration, and
// marks the global meaning as overridden.
func TestHelpSettings(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) { tm.Type("5") })
	for _, want := range []string{"Keys · Settings tab", "remove the selected integration", "rotate the selected integration's token", "finish task (mark done, clean up) (overridden here)"} {
		if !strings.Contains(frame, want) {
			t.Errorf("Settings help lacks %q:\n%s", want, frame)
		}
	}
	golden.RequireEqual(t, []byte(frame))
}

// R4.S3: Plan help lists approve, reject, skip and adopt.
func TestHelpPlan(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) { tm.Type("P") }) // showing a tab focuses it
	for _, want := range []string{"Keys · Plan tab", "approve the stage", "reject the stage", "skip an optional stage", "adopt a changed workflow"} {
		if !strings.Contains(frame, want) {
			t.Errorf("Plan help lacks %q:\n%s", want, frame)
		}
	}
}

// R4.S5: the scroll tabs list g/G and r.
func TestHelpReader(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) { tm.Type("C") })
	for _, want := range []string{"Keys · Context / Activity", "g/G", "refresh this tab"} {
		if !strings.Contains(frame, want) {
			t.Errorf("Reader help lacks %q:\n%s", want, frame)
		}
	}
}

// LOCAL-12 R11.S7: the Changes tab has its own help section.
func TestHelpChanges(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) { tm.Type("D") })
	for _, want := range []string{"Keys · Changes tab", "select a file or directory", "mark the file viewed", "refresh this tab"} {
		if !strings.Contains(frame, want) {
			t.Errorf("Changes help lacks %q:\n%s", want, frame)
		}
	}
}

// R3.S3: on a short terminal the context section is still the first thing shown.
func TestHelpShortTerminalShowsContext(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(100, 20))
	waitFor(t, tm, "esm-api")
	tm.Type("?")
	waitFor(t, tm, "j/k scroll")
	frame := finalFrame(t, tm)
	if !strings.Contains(frame, "Keys · Tickets") {
		t.Errorf("context section not visible without scrolling:\n%s", frame)
	}
}

// R2.S1 golden: the bar on the Settings tab.
func TestStatusBarSettingsGolden(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(100, 30))
	waitFor(t, tm, "esm-api")
	tm.Type("5")
	waitFor(t, tm, "r rotate")
	frame := finalFrame(t, tm)
	lines := strings.Split(frame, "\n")
	golden.RequireEqual(t, []byte(lines[len(lines)-1]))
}

// Review item 1: the Sessions tab lists real entries, not an empty section.
func TestHelpSessions(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) { tm.Type("2") })
	for _, want := range []string{"Keys · Sessions tab", "resume or open the selected session", "terminate a live session"} {
		if !strings.Contains(frame, want) {
			t.Errorf("Sessions help lacks %q:\n%s", want, frame)
		}
	}
}

// R4.S5: the Plugins help lists analyze and install even without the plugin service.
func TestHelpPlugins(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) { tm.Type("4") })
	for _, want := range []string{"Keys · Plugins tab", "analyze this repo", "install the selected plugin"} {
		if !strings.Contains(frame, want) {
			t.Errorf("Plugins help lacks %q:\n%s", want, frame)
		}
	}
}

// R3.S4: with no context of its own (Workflows sidebar tab, Plan tab shown,
// sidebar focus) the help shows only the Global section.
func TestHelpGlobalFallback(t *testing.T) {
	frame := openHelp(t, func(tm *teatest.TestModel) {
		tm.Type("3")
		tm.Type("P")
		tm.Send(tea.KeyPressMsg{Code: tea.KeyTab}) // back to the sidebar
	})
	if strings.Contains(frame, "Workflows tab") || strings.Contains(frame, "Plan tab") || strings.Contains(frame, "Keys · Tickets") {
		t.Errorf("fallback help should have no context section:\n%s", frame)
	}
}

// R5.S4: while the Tickets filter is being typed the bar keeps the tab's hints.
func TestStatusBarWhileFiltering(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(registered()), teatest.WithInitialTermSize(120, 30))
	waitFor(t, tm, "esm-api")
	tm.Type("/")
	waitFor(t, tm, "/ filter")
	tm.Type("abc")
	frame := finalFrame(t, tm)
	lines := strings.Split(frame, "\n")
	if bar := lines[len(lines)-1]; !strings.Contains(bar, "NAV") || !strings.Contains(bar, "/ filter") || !strings.HasSuffix(strings.TrimSpace(strings.SplitN(bar, "Registered", 2)[0]), "q quit") {
		t.Errorf("bar while filtering: %q", bar)
	}
}
