package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/tui/theme"
)

const (
	defaultBusyDelay = 2 * time.Second
	defaultBusyTick  = time.Second
)

// busyInfo is the state of the one blocking action in flight (m.busy holds its
// label). Each action gets its own context, a child of the app context, so
// Esc cancels only that action and quitting cancels it too.
type busyInfo struct {
	seq         int // identifies the action; stale ticks carry an old seq
	start       time.Time
	cancel      context.CancelFunc
	cancellable bool
	cancelled   bool // Esc pressed on a cancellable action
	refused     bool // Esc pressed on a non-cancellable action
	shutdown    bool // the "Stopping sessions…" action
	label       string
}

// busyTickMsg re-renders the elapsed time while an action is busy.
type busyTickMsg struct{ seq int }

// runBusy marks the model busy with label and runs fn with the action's own
// context. cancellable must be true only for actions that are side-effect free
// or that test before they write; anything else keeps the safe default (false).
func (m *Model) runBusy(label string, cancellable bool, fn func(ctx context.Context) tea.Msg) tea.Cmd {
	ctx := m.beginBusy(label, cancellable)
	return tea.Batch(func() tea.Msg { return fn(ctx) }, m.busyTickCmd())
}

// beginBusy relies on one action being busy at a time (the key guard in onKey
// enforces it), so it does not cancel the context of a previous action.
func (m *Model) beginBusy(label string, cancellable bool) context.Context {
	ctx, cancel := context.WithCancel(m.ctx)
	m.bz = busyInfo{
		seq:         m.bz.seq + 1,
		start:       time.Now(),
		cancel:      cancel,
		cancellable: cancellable,
		label:       label,
	}
	m.busy = label
	return ctx
}

// endBusy clears the busy state when an action's result arrives. It reports
// whether the result is a cancellation (the user pressed Esc and the action
// returned context.Canceled); the caller then shows m.setCancelled instead of
// the error. A success after Esc is a normal success. While the shutdown is
// running a late result of the previous action is ignored.
func (m *Model) endBusy(err error) (cancelled bool) {
	if m.bz.shutdown {
		// Quitting cancelled the action: report that as a cancellation, not
		// as a "context canceled" error, and keep the shutdown label.
		return errors.Is(err, context.Canceled)
	}
	cancelled = m.bz.cancelled && errors.Is(err, context.Canceled)
	if m.bz.cancel != nil {
		m.bz.cancel()
	}
	m.lastBusy = m.bz.label
	m.bz = busyInfo{seq: m.bz.seq}
	m.busy = ""
	return cancelled
}

// setCancelled shows the "Cancelled <label>" notice for the action endBusy just closed.
func (m *Model) setCancelled() {
	if m.bz.shutdown {
		return // quitting: nothing worth saying
	}
	m.setNotice("Cancelled "+strings.TrimSuffix(m.lastBusy, "…"), false)
}

// cancelBusyAction cancels the in-flight action, if any (quit confirm).
func (m *Model) cancelBusyAction() {
	if m.busy != "" && m.bz.cancel != nil && m.bz.cancellable {
		m.bz.cancelled = true
		m.bz.cancel()
	}
}

// pressEsc is Esc while an action is busy: cancel it, or say it can't be.
func (m *Model) pressEsc() {
	switch {
	case m.bz.cancelled || m.bz.shutdown:
	case m.bz.cancellable:
		m.cancelBusyAction()
	default:
		m.bz.refused = true // busyLabel says so; a notice would outlive the action
	}
}

func (m *Model) busyTickCmd() tea.Cmd {
	seq, d := m.bz.seq, m.opts.BusyTick
	return tea.Tick(d, func(time.Time) tea.Msg { return busyTickMsg{seq: seq} })
}

func (m *Model) onBusyTick(msg busyTickMsg) tea.Cmd {
	if m.busy == "" || msg.seq != m.bz.seq {
		return nil
	}
	return m.busyTickCmd()
}

// onBusyKey handles a key while a blocking action runs in NAV mode with no
// modal: q opens the quit confirm, Esc cancels, everything else is dropped.
func (m *Model) onBusyKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "q", "ctrl+c":
		if !m.bz.shutdown {
			m.modal, m.quitBack = modalQuit, modalNone
		}
	case "esc":
		m.pressEsc()
	}
	return m, nil
}

// isFormModal reports the forms that stay open while their action runs: the
// Settings forms and the new-task modal.
func (m *Model) isFormModal() bool {
	return m.modal == modalJiraForm || m.modal == modalLinearForm || m.modal == modalGitHubForm || m.modal == modalNewTask
}

// busyLabel is the status-bar text: the label, plus elapsed time and the key
// hint once the action has been busy for BusyDelay.
func (m *Model) busyLabel() string {
	label := m.busy
	switch {
	case m.bz.cancelled:
		return "Cancelling " + label + " · " + m.quitHint() + " quit"
	case m.bz.refused:
		return label + " can't be cancelled safely · " + m.quitHint() + " to quit"
	}
	el := time.Since(m.bz.start)
	if el < m.opts.BusyDelay {
		return label
	}
	hint := m.quitHint() + " quit"
	if m.bz.cancellable {
		hint = "esc cancel"
	}
	return label + " " + formatElapsed(el) + " · " + hint
}

func formatElapsed(d time.Duration) string {
	s := int(d.Seconds())
	if s < 60 {
		return fmt.Sprintf("%ds", s)
	}
	return fmt.Sprintf("%dm%02ds", s/60, s%60)
}

// formHint is the key hint at the bottom of a form (a Settings form or the
// new-task modal). The forms are modals that cover the status bar, so while
// the form's action runs the busy label (with elapsed time and cancel hint)
// replaces the hint.
func (m *Model) formHint(hint string) string {
	if m.busy != "" {
		return theme.Info.Render(m.busyLabel())
	}
	return theme.Dim.Render(hint)
}

// quitHint names the key that opens the quit confirm: q, except inside a form
// where q types into the field.
func (m *Model) quitHint() string {
	if m.isFormModal() {
		return "ctrl+c"
	}
	return "q"
}
