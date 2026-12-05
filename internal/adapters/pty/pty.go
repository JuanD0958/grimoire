// Package pty implements ports.ProcessHost with creack/pty (macOS/Linux).
package pty

import (
	"errors"
	"os"
	"os/exec"
	"syscall"

	cpty "github.com/creack/pty"

	"github.com/JuanD0958/grimoire/internal/ports"
)

// Host starts processes in pseudo-terminals.
type Host struct{}

var _ ports.ProcessHost = Host{}

// Start launches spec in a new PTY of the given size. The child gets its own
// session (setsid), so its process group id equals its pid and the whole
// group can be signalled (security S9).
func (Host) Start(spec ports.LaunchSpec, size ports.Size) (ports.Process, error) {
	if len(spec.Argv) == 0 {
		return nil, errors.New("empty argv")
	}
	cmd := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	f, err := cpty.StartWithSize(cmd, winsize(size))
	if err != nil {
		return nil, err
	}
	return &process{cmd: cmd, f: f}, nil
}

func winsize(s ports.Size) *cpty.Winsize {
	return &cpty.Winsize{Cols: uint16(max(s.Cols, 1)), Rows: uint16(max(s.Rows, 1))}
}

type process struct {
	cmd *exec.Cmd
	f   *os.File
}

func (p *process) Read(b []byte) (int, error)  { return p.f.Read(b) }
func (p *process) Write(b []byte) (int, error) { return p.f.Write(b) }
func (p *process) Pid() int                    { return p.cmd.Process.Pid }
func (p *process) Close() error                { return p.f.Close() }

func (p *process) Resize(s ports.Size) error { return cpty.Setsize(p.f, winsize(s)) }

func (p *process) Signal(sig os.Signal) error {
	s, ok := sig.(syscall.Signal)
	if !ok {
		return p.cmd.Process.Signal(sig)
	}
	err := syscall.Kill(-p.cmd.Process.Pid, s)
	if errors.Is(err, syscall.ESRCH) {
		return nil
	}
	return err
}

func (p *process) Wait() (int, error) {
	err := p.cmd.Wait()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return -1, nil
		}
		return ee.ExitCode(), nil
	}
	if err != nil {
		return -1, err
	}
	return 0, nil
}
