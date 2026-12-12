//go:build !windows

package settings

import (
	"os"
	"syscall"
)

func lockSettings(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
}
