//go:build !darwin && !linux && !windows

package processid

import (
	"fmt"
	"time"
)

func Identity(pid int) (int, string, error) {
	return 0, "", fmt.Errorf("process identity is unsupported on this platform")
}

func Parent(pid int) (int, error) {
	return 0, fmt.Errorf("process ancestry is unsupported on this platform")
}

func StartedAt(pid int) (time.Time, error) {
	return time.Time{}, fmt.Errorf("process start time is unsupported on this platform")
}
