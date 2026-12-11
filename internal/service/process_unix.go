//go:build unix

package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

type platformProcess struct{}

func startPlatformProcess(cmd *exec.Cmd) (platformProcess, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return platformProcess{}, cmd.Start()
}

func (pm *ProcessManager) releasePlatformAfterExit() {}

func runPlatformShutdownCommand(cmd *exec.Cmd) error { return cmd.Run() }

func (pm *ProcessManager) signalProcess(pid, signal int, parentOnly bool) (bool, error) {
	targetPID := -pid
	if parentOnly {
		targetPID = pid
	}
	if err := syscall.Kill(targetPID, syscall.Signal(signal)); err != nil && !errors.Is(err, syscall.ESRCH) {
		return false, fmt.Errorf("send signal %d to PID %d: %w", signal, targetPID, err)
	}
	return true, nil
}

func (pm *ProcessManager) processGroupAlive(pid int) bool {
	return !errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH)
}

func (pm *ProcessManager) killProcess(pid int, done <-chan struct{}) error {
	targetPID := -pid
	if !pm.processGroupAlive(pid) {
		return nil
	}
	if err := syscall.Kill(targetPID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
		return fmt.Errorf("send SIGKILL to PID %d: %w", targetPID, err)
	}
	if !channelClosed(done) {
		<-done
	}
	return nil
}

func platformExitCode(state *os.ProcessState) int {
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return state.ExitCode()
}
