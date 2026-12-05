// Command grimoire is the composition root: it wires adapters into the
// application services and starts the TUI.
//
//	grimoire            start the TUI
//	grimoire --version  print the version
//	grimoire hook …     hidden: Claude Code hook bridge (implemented in M2)
package main

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"

	"github.com/JuanD0958/grimoire/internal/adapters/claude"
	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/adapters/git"
	"github.com/JuanD0958/grimoire/internal/adapters/logfile"
	"github.com/JuanD0958/grimoire/internal/app/environments"
	"github.com/JuanD0958/grimoire/internal/app/onboarding"
	"github.com/JuanD0958/grimoire/internal/buildinfo"
	"github.com/JuanD0958/grimoire/internal/domain/config"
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
			// Hidden hook bridge. M2 implements event recording and gating; until
			// then it must never block the runtime, so drain stdin and succeed.
			_, _ = io.Copy(io.Discard, stdin)
			return 0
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

	lock, err := fsstore.AcquireLock(home.LockPath())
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

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	m := tui.New(tui.Options{
		Envs:       environments.New(g, home, worktreeRoot, nil),
		Onboarding: onboarding.New(g, rt),
		Cwd:        cwd,
		Version:    buildinfo.Short(),
	})
	_, err = tea.NewProgram(m).Run()
	log.Info("exit", "err", err)
	return err
}
