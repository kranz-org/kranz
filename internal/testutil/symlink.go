package testutil

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"testing"
)

// Symlink creates a fixture link, skipping when Windows denies symlink privileges.
func Symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		const privilegeNotHeld = syscall.Errno(1314) // ERROR_PRIVILEGE_NOT_HELD
		if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
			t.Skip("symlinks require elevated privileges or Developer Mode on Windows")
		}
		t.Fatal(err)
	}
}
