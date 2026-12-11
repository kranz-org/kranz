package port

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// TerminateExternalPID stops the exact process selected by the user. It first
// attempts platform-specific graceful shutdown before forcing termination. Kranz ownership is checked by the caller before this function.
func TerminateExternalPID(pid int, grace time.Duration) error {
	if pid <= 1 {
		return fmt.Errorf("refusing to stop protected PID %d", pid)
	}
	if pid == os.Getpid() {
		return errors.New("refusing to stop the Kranz process")
	}

	return terminatePID(pid, grace)
}
