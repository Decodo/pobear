//go:build unix

package tiers

import (
	"os/exec"
	"sync"
	"syscall"
)

type processTree struct {
	once sync.Once
	pid  int
}

func (t *processTree) start(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	t.pid = cmd.Process.Pid
	return nil
}

func (t *processTree) kill() {
	t.once.Do(func() { _ = syscall.Kill(-t.pid, syscall.SIGKILL) })
}
