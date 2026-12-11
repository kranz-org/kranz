//go:build unix

package logcommand

import (
	"errors"
	"os/exec"
	"syscall"
)

type processGroup struct{ pid int }

func startProcessGroup(command *exec.Cmd) (processGroup, error) {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	command.Cancel = func() error {
		err := syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return nil
		}
		return err
	}
	if err := command.Start(); err != nil {
		return processGroup{}, err
	}
	return processGroup{pid: command.Process.Pid}, nil
}

func (group processGroup) kill() {
	if group.pid > 0 {
		_ = syscall.Kill(-group.pid, syscall.SIGKILL)
	}
}

func (group processGroup) close() { group.kill() }
