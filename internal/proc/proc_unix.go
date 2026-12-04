//go:build !windows

package proc

import (
	"errors"
	"os/exec"
	"sync"
	"syscall"
)

// Group on Unix is a process group per launched program. Used for tests and
// as the base for a later macOS port.
type Group struct {
	mu    sync.Mutex
	cmds  []*exec.Cmd
	ended bool
}

func NewGroup() (*Group, error) { return &Group{}, nil }

func (g *Group) Start(s Spec) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended {
		return 0, errors.New("session ended")
	}
	cmd := exec.Command(s.Exe, s.Args...)
	cmd.Dir, cmd.Env = s.Dir, s.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	go cmd.Wait()
	g.cmds = append(g.cmds, cmd)
	return cmd.Process.Pid, nil
}

func (g *Group) Active() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := 0
	for _, c := range g.cmds {
		if syscall.Kill(-c.Process.Pid, 0) == nil {
			n++
		}
	}
	return n
}

func (g *Group) Kill() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ended = true
	for _, c := range g.cmds {
		syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
	}
}

// Track is a no-op on Unix.
func (g *Group) Track(root string) {}

// Process is a running program found by Find.
type Process struct {
	PID  int    `json:"pid"`
	Path string `json:"path"`
}

// Under lists processes whose executable lies in root (Windows only).
func Under(root string) []int { return nil }

// Find is Windows only.
func Find(root string) []Process { return nil }

// KillUnder is Windows only.
func KillUnder(root string) {}

func (g *Group) PIDs() []int {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []int
	for _, c := range g.cmds {
		out = append(out, c.Process.Pid)
	}
	return out
}
