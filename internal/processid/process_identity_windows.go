//go:build windows

package processid

import (
	"errors"
	"fmt"
	"math"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func Identity(pid int) (int, string, error) {
	fingerprint, _, err := queryIdentity(pid)
	if err != nil {
		return 0, "", err
	}
	// Windows has no POSIX process group ID. Kranz uses the group leader's PID.
	return pid, fingerprint, nil
}

func StartedAt(pid int) (time.Time, error) {
	_, startedAt, err := queryIdentity(pid)
	return startedAt, err
}

func queryIdentity(pid int) (string, time.Time, error) {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return "", time.Time{}, fmt.Errorf("invalid process ID %d", pid)
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return "", time.Time{}, fmt.Errorf("open process %d: %w", pid, os.ErrNotExist)
	}
	if err != nil {
		return "", time.Time{}, fmt.Errorf("open process %d: %w", pid, err)
	}
	defer windows.CloseHandle(handle)
	return IdentityFromHandle(pid, handle)
}

// IdentityFromHandle reads the identity of pid using its open process handle.
// The caller retains ownership of the handle and must hold query and synchronize access.
func IdentityFromHandle(pid int, handle windows.Handle) (string, time.Time, error) {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(handle, &creation, &exit, &kernel, &user); err != nil {
		return "", time.Time{}, fmt.Errorf("get process %d times: %w", pid, err)
	}
	status, err := windows.WaitForSingleObject(handle, 0)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("check process %d status: %w", pid, err)
	}
	if status == windows.WAIT_OBJECT_0 {
		return "", time.Time{}, fmt.Errorf("process %d exited: %w", pid, os.ErrNotExist)
	}
	start := creation.Nanoseconds()
	return fmt.Sprintf("win:%d:%d", pid, start), time.Unix(0, start).UTC(), nil
}

func Parent(pid int) (int, error) {
	if pid <= 0 || uint64(pid) > math.MaxUint32 {
		return 0, fmt.Errorf("invalid process ID %d", pid)
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, fmt.Errorf("snapshot processes: %w", err)
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		if entry.ProcessID == uint32(pid) {
			return int(entry.ParentProcessID), nil
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return 0, fmt.Errorf("find process %d parent: %w", pid, os.ErrNotExist)
	}
	return 0, fmt.Errorf("enumerate processes: %w", err)
}
