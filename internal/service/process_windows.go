package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/kranz-org/kranz/internal/winproc"
)

type platformProcess struct{ group *winproc.Group }

func startPlatformProcess(cmd *exec.Cmd) (platformProcess, error) {
	group, err := winproc.Start(cmd)
	return platformProcess{group: group}, err
}

func runPlatformShutdownCommand(cmd *exec.Cmd) error {
	group, err := winproc.Start(cmd)
	if err != nil {
		return err
	}
	return errors.Join(cmd.Wait(), group.Close())
}

func (pm *ProcessManager) releasePlatformAfterExit() {
	// Stop may still be waiting for graceful shutdown of the descendants.
	// The done channel is already closed so it can finish before we close
	// the job. Natural exit also releases the job when no stop is in flight.
	pm.stopMu.Lock()
	defer pm.stopMu.Unlock()
	if pm.platform.group != nil {
		_ = pm.platform.group.Close()
	}
}

func (pm *ProcessManager) signalProcess(_ int, signal int, parentOnly bool) (bool, error) {
	group := pm.platform.group
	if signal == signalKill {
		err := group.Kill()
		if errors.Is(err, os.ErrProcessDone) {
			return true, nil
		}
		return true, err
	}
	// CTRL_BREAK_EVENT is addressed to a whole console group.
	if parentOnly {
		return true, nil
	}
	return group.Break(), nil
}

func (pm *ProcessManager) processGroupAlive(_ int) bool {
	return pm.platform.group != nil && pm.platform.group.Alive()
}

func (pm *ProcessManager) killProcess(pid int, done <-chan struct{}) error {
	group := pm.platform.group
	if err := group.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return fmt.Errorf("terminate process group %d: %w", pid, err)
	}
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-done:
		return group.Close()
	case <-timer.C:
		return errors.Join(fmt.Errorf("waiting for process group %d to stop", pid), group.Close())
	}
}

func platformExitCode(state *os.ProcessState) int { return state.ExitCode() }
