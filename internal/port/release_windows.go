package port

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/kranz-org/kranz/internal/winproc"
	"golang.org/x/sys/windows"
)

func terminatePID(pid int, grace time.Duration) error {
	if uint64(pid) > math.MaxUint32 {
		return fmt.Errorf("invalid process ID %d", pid)
	}
	process, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open PID %d: %w", pid, err)
	}
	defer windows.CloseHandle(process)
	if grace > 0 && windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(pid)) == nil {
		milliseconds := min(grace.Milliseconds(), int64(windows.INFINITE)-1)
		status, err := windows.WaitForSingleObject(process, uint32(milliseconds))
		if err != nil {
			return fmt.Errorf("wait for PID %d: %w", pid, err)
		}
		if status == windows.WAIT_OBJECT_0 {
			return nil
		}
	}
	if err := winproc.Terminate(process); err != nil {
		return fmt.Errorf("terminate PID %d: %w", pid, err)
	}
	return nil
}
