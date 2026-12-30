// Command grimoire is the composition root: it wires adapters into the
// application services and starts the TUI.
//
//	grimoire            start the TUI
//	grimoire --version  print the version
//	grimoire hook …     hidden: Claude Code hook bridge (implemented in M2)
//	grimoire workflow lint <dir> [--json]
//	                    hidden: lint a workflow folder (errors exit 1, warnings only exit 0)
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/adapters/browser"
	"github.com/JuanD0958/grimoire/internal/adapters/claude"
	"github.com/JuanD0958/grimoire/internal/adapters/filesecrets"
	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/adapters/github"
	"github.com/JuanD0958/grimoire/internal/adapters/jira"
	"github.com/JuanD0958/grimoire/internal/adapters/legacy"
	"github.com/JuanD0958/grimoire/internal/adapters/linear"
	"github.com/JuanD0958/grimoire/internal/adapters/logfile"
	"github.com/JuanD0958/grimoire/internal/adapters/pty"
	"github.com/JuanD0958/grimoire/internal/adapters/reposcan"
	"github.com/JuanD0958/grimoire/internal/adapters/vt"
	"github.com/JuanD0958/grimoire/internal/app/auditor"
	"github.com/JuanD0958/grimoire/internal/app/creator"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/integrations"
	"github.com/JuanD0958/grimoire/internal/app/onboarding"
	"github.com/JuanD0958/grimoire/internal/app/plugins"
	"github.com/JuanD0958/grimoire/internal/app/sessions"
	"github.com/JuanD0958/grimoire/internal/app/tasks"
	"github.com/JuanD0958/grimoire/internal/app/tickets"
	"github.com/JuanD0958/grimoire/internal/app/workflows"
	"github.com/JuanD0958/grimoire/internal/buildinfo"
	"github.com/JuanD0958/grimoire/internal/domain/config"
	"github.com/JuanD0958/grimoire/internal/domain/integration"
	"github.com/JuanD0958/grimoire/internal/domain/task"
	"github.com/JuanD0958/grimoire/internal/domain/workflow"
	"github.com/JuanD0958/grimoire/internal/ports"
	"github.com/JuanD0958/grimoire/internal/tui"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "--version", "-version", "version":
			fmt.Fprintln(stdout, "grimoire", buildinfo.String())
			return 0
		case "hook":
			return runHook(args[1:], stdin, stderr)
		case "workflow":
			return runWorkflow(args[1:], stdout, stderr)
		default:
			fmt.Fprintf(stderr, "grimoire: unknown argument %q\nRun `grimoire` to start, or `grimoire --version`.\n", args[0])
			return 2
		}
	}
	if err := runTUI(); err != nil {
		var locked fsstore.ErrLocked
		if errors.As(err, &locked) {
			fmt.Fprintf(stderr, "grimoire: %v. Only one instance can run at a time.\n", locked)
			return 1
		}
		fmt.Fprintln(stderr, "grimoire:", err)
		return 1
	}
	return 0
}

func runTUI() error {
	root, err := fsstore.DefaultHomeDir()
	if err != nil {
		return err
	}
	home, err := fsstore.NewHome(root, config.Defaults(claude.Name, claude.DefaultSettings()))
	if err != nil {
		return err
	}
	if _, err := home.Init(); err != nil {
		return fmt.Errorf("initialize %s: %w", root, err)
	}

	lock, syncErr, err := startUnderLock(home)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Release() }()

	lw, err := logfile.Open(home.LogPath(), 5<<20, 3)
	if err != nil {
		return err
	}
	defer lw.Close()
	log := logfile.NewLogger(lw, slog.LevelInfo)
	slog.SetDefault(log)
	log.Info("start", "version", buildinfo.String(), "home", root)
	if syncErr != nil { // never fatal: the protected workflow reports it when loaded
		log.Warn("protected workflows unavailable", "err", syncErr)
	}

	settings, err := home.LoadSettings()
	if err != nil {
		return fmt.Errorf("settings: %w", err)
	}
	worktreeRoot, err := filepath.Abs(fsstore.ExpandHome(settings.Sessions.WorktreeRoot))
	if err != nil {
		return err
	}

	g := git.New()
	rt := claude.New(claude.BinaryFromSettings(settings.Runtime.Runtimes[claude.Name]))
	rt.PluginRoot = filepath.Join(root, "runtime", claude.Name)
	rt.GrimoireVersion = buildinfo.Short()

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	var extra []string
	if raw, ok := settings.Runtime.Runtimes[claude.Name]["extra_args"].([]any); ok {
		for _, a := range raw {
			if s, ok := a.(string); ok {
				extra = append(extra, s)
			}
		}
	}

	envSvc := environments.New(g, home, worktreeRoot, nil)
	wfSvc := workflows.New(home, home, home, currentUser(), nil).WithInstaller(home).WithAuditStore(home).WithModel(claude.ConfiguredModel(extra))
	mgr := sessions.New(sessions.Deps{
		Runtime: rt, Host: pty.Host{}, Terminals: vt.Factory{},
		Tasks: home, Sessions: home, Events: home.Events(), Workflows: wfSvc, Memory: home, Specs: home, Log: log,
	}, sessions.Config{
		HookCommand:      []string{exe, "hook"},
		ProtectedPaths:   protectedPaths(home.SecretsPath()),
		ExtraArgs:        extra,
		TerminateTimeout: settings.Sessions.TerminateTimeout.Duration,
		HomeDir:          root,
	})
	if envs, err := envSvc.List(context.Background()); err == nil {
		if n, err := mgr.Recover(context.Background(), envs); n > 0 || err != nil {
			log.Info("recovered sessions", "suspended", n, "err", err)
		}
	}
	defer mgr.Shutdown() // safety net; normally done by the quit flow

	secrets := filesecrets.New(home.SecretsPath())
	integSvc := integrations.New(home, secrets, trackerFactory{}, legacy.Config{Path: filepath.Join(root, "config.yaml")}, browser.System{})
	ticketSvc := tickets.New(home, integSvc, home, g, nil)
	taskSvc := tasks.New(tasks.Deps{
		Git: g, Worktrees: g, Changes: g, CodeHost: github.New(), Projects: home, Tasks: home, Sessions: home, Runtime: rt, Live: mgr,
	}, worktreeRoot)

	creatorSvc := creator.New(taskSvc, wfSvc, home, home)
	auditorSvc := auditor.New(taskSvc, wfSvc, home)

	m := tui.New(tui.Options{
		Envs:           envSvc,
		Onboarding:     onboarding.New(g, rt),
		Sessions:       mgr,
		Tasks:          taskSvc,
		Tickets:        ticketSvc,
		Integrations:   integSvc,
		Workflows:      wfSvc,
		Creator:        creatorSvc,
		Auditor:        auditorSvc,
		Plugins:        plugins.New(rt, reposcan.Scanner{}, home, home, nil),
		SkillPreview:   claude.SkillMarkdown,
		Cwd:            cwd,
		Version:        buildinfo.Short(),
		LogPath:        home.LogPath(),
		Mouse:          settings.UI.Mouse,
		SelectModifier: selectModifier(os.Getenv("TERM_PROGRAM"), os.Getenv("TERM")),
		PrefixKey:      settings.UI.PrefixKey,
		FPS:            settings.UI.FPS,
	})
	_, err = tea.NewProgram(m, tea.WithFPS(max(settings.UI.FPS, 30))).Run()
	log.Info("exit", "err", err)
	return err
}

// runHook is the hidden hook bridge (`grimoire hook <event>`): it appends the
// hook payload to ~/.grimoire/runtime/sessions/<session_id>/events.jsonl.
// It must be fast, never touch the network, and never block the runtime, so
// every failure is logged to stderr and it still exits 0 (security S10).
func runHook(args []string, stdin io.Reader, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "grimoire hook: expected one event name")
		return 0
	}
	payload, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		return 0
	}
	var p struct {
		SessionID string `json:"session_id"`
	}
	if json.Unmarshal(payload, &p) != nil || p.SessionID == "" {
		return 0
	}
	root, err := fsstore.DefaultHomeDir()
	if err != nil {
		return 0
	}
	home, err := fsstore.NewHome(root, config.Settings{})
	if err != nil {
		return 0
	}
	events := home.Events()
	if err := events.Append(p.SessionID, args[0], payload); err != nil {
		fmt.Fprintln(stderr, "grimoire hook:", err)
	}
	if args[0] == "prompt" {
		if ok, reason := gatePrompt(events, p.SessionID, payload); !ok {
			fmt.Fprintln(stderr, reason)
			return 2 // UserPromptSubmit exit 2 = block the prompt, show stderr (M0 B3)
		}
	}
	return 0
}

// gatePrompt enforces approval gating for "/grimoire:<skill>" prompts using
// the gates written at launch and the task's current state (task.yaml).
func gatePrompt(events *fsstore.EventLog, sessionID string, payload []byte) (bool, string) {
	var p struct {
		Prompt string `json:"prompt"`
	}
	_ = json.Unmarshal(payload, &p)
	skill, ok := workflow.SkillFromPrompt(p.Prompt)
	if !ok {
		return true, ""
	}
	raw, err := events.ReadFile(sessionID, sessions.GatesFile)
	if err != nil {
		return true, "" // not a Grimoire-gated session
	}
	var gates sessions.Gates
	if json.Unmarshal(raw, &gates) != nil {
		return true, ""
	}
	gate, ok := gates.Gates[skill]
	if !ok || len(gate.Requires) == 0 {
		return true, ""
	}
	var t task.Task
	if err := fsstore.ReadYAML(filepath.Join(gates.TaskDir, "task.yaml"), fsstore.SchemaTask, &t); err != nil || t.Workflow == nil {
		return false, "Grimoire couldn't read this task's workflow state, so /grimoire:" + skill + " is blocked. Open the Plan tab in Grimoire."
	}
	return gate.Check(*t.Workflow)
}

// protectedPaths lists the secrets file and, if it's a symlink, its target,
// so deny rules can't be bypassed through the resolved path (ADR-0012).
func protectedPaths(secrets string) []string {
	out := []string{secrets}
	if real, err := filepath.EvalSymlinks(secrets); err == nil && real != secrets {
		out = append(out, real)
	}
	return out
}

// currentUser is recorded as the approver of workflow stages.
func currentUser() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// selectModifier is the key that bypasses mouse capture for text selection
// in the user's terminal ("" when unknown).
func selectModifier(termProgram, term string) string {
	switch {
	case termProgram == "iTerm.app":
		return "⌥"
	case termProgram == "ghostty", termProgram == "WezTerm",
		strings.Contains(term, "kitty"), strings.Contains(term, "alacritty"):
		return "⇧"
	}
	return ""
}

// trackerFactory combines the tracker adapters into ports.TrackerFactory.
type trackerFactory struct {
	jira   jira.Factory
	linear linear.Factory
	github github.Factory
}

func (f trackerFactory) Jira(cfg integration.Jira, token string) ports.Tracker {
	return f.jira.Jira(cfg, token)
}

func (f trackerFactory) Linear(cfg integration.Linear, token string) ports.Tracker {
	return f.linear.Linear(cfg, token)
}

func (f trackerFactory) GitHub(cfg integration.GitHub) ports.Tracker {
	return f.github.GitHub(cfg)
}
