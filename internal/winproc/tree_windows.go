package winproc

import (
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"github.com/kranz-org/kranz/internal/processid"
	"golang.org/x/sys/windows"
)

// ProcessSnapshot returns the PID and parent relationships captured by Toolhelp.
func ProcessSnapshot() ([]windows.ProcessEntry32, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snapshot)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	var entries []windows.ProcessEntry32
	for err = windows.Process32First(snapshot, &entry); err == nil; err = windows.Process32Next(snapshot, &entry) {
		entries = append(entries, entry)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return entries, nil
}

// TerminateTree stops a root whose caller has already verified ownership on
// this handle. The pinned parent and snapshot times bound each child's birth.
func TerminateTree(pid int, process windows.Handle) error {
	return terminateTree(pid, process, make(map[int]bool))
}

func terminateTree(pid int, process windows.Handle, seen map[int]bool) error {
	if seen[pid] {
		return nil
	}
	seen[pid] = true
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &creation, &exit, &kernel, &user); err != nil {
		return fmt.Errorf("get process %d creation time: %w", pid, err)
	}
	if err := Terminate(process); err != nil {
		return fmt.Errorf("terminate process %d: %w", pid, err)
	}

	snapshotTime := time.Now()
	entries, err := ProcessSnapshot()
	if err != nil {
		return fmt.Errorf("snapshot descendants of process %d: %w", pid, err)
	}
	for _, entry := range entries {
		if entry.ParentProcessID != uint32(pid) || entry.ProcessID <= 1 || seen[int(entry.ProcessID)] {
			continue
		}
		err = errors.Join(err, terminateChild(entry.ProcessID, time.Unix(0, creation.Nanoseconds()), snapshotTime, seen))
	}
	return err
}

func terminateChild(pid uint32, parentBirth, snapshotTime time.Time, seen map[int]bool) error {
	child, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("open child process %d: %w", pid, err)
	}
	defer windows.CloseHandle(child)
	_, birth, err := processid.IdentityFromHandle(int(pid), child)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if birth.Before(parentBirth) || birth.After(snapshotTime) {
		return nil
	}
	return terminateTree(int(pid), child, seen)
}

// Terminate waits until a verified process has stopped creating descendants.
func Terminate(process windows.Handle) error {
	if exited(process) {
		return nil
	}
	terminateErr := windows.TerminateProcess(process, 1)
	// A process can start exiting between our check and TerminateProcess.
	// Access denied counts as success only when this handle becomes signaled.
	if terminateErr != nil && !errors.Is(terminateErr, windows.ERROR_ACCESS_DENIED) {
		return terminateErr
	}
	status, err := windows.WaitForSingleObject(process, 5000)
	if err == nil && status == windows.WAIT_OBJECT_0 {
		return nil
	}
	if terminateErr != nil {
		return terminateErr
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("waiting for process termination: status %d", status)
}
