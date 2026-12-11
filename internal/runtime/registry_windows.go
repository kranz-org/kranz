//go:build windows

package runtime

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/kranz-org/kranz/internal/processid"
	"github.com/kranz-org/kranz/internal/winipc"
	"github.com/kranz-org/kranz/internal/winproc"
	"golang.org/x/sys/windows"
)

func defaultRegistryRoot() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	userHash, err := winipc.CurrentUserHash()
	if err != nil {
		return "", err
	}
	run := filepath.Join(base, "kranz", "run")
	if err := ensureOwnedDirectory(filepath.Dir(run)); err != nil {
		return "", err
	}
	if err := ensureOwnedDirectory(run); err != nil {
		return "", err
	}
	return filepath.Join(run, userHash), nil
}

func registrySocketRoot(root string) (string, error) { return root, nil }

func ensureOwnedDirectory(path string) error {
	path = filepath.Clean(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sid, err := winipc.CurrentUserSID()
	if err != nil {
		return err
	}
	// Both children and files inherit full access for the current user.
	acl := "(A;OICI;FA;;;" + sid.String() + ")"
	wanted, err := windows.SecurityDescriptorFromString("D:P" + acl)
	if err != nil {
		return err
	}
	attributes := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: wanted,
	}
	err = windows.CreateDirectory(name, &attributes)
	if err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		return fmt.Errorf("create private directory: %w", err)
	}

	handle, err := windows.CreateFile(name, windows.READ_CONTROL|windows.WRITE_DAC|windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return fmt.Errorf("open private directory: %w", err)
	}
	defer windows.CloseHandle(handle)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return fmt.Errorf("%s is not a real directory", path)
	}
	actual, err := windows.GetSecurityInfo(handle, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := actual.Owner()
	if err != nil {
		return err
	}
	if owner == nil || (!owner.Equals(sid) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid)) {
		return fmt.Errorf("%s is not owned by the current user or Administrators", path)
	}
	_, actualDACL, _ := strings.Cut(actual.String(), "D:")
	options, actualACE, _ := strings.Cut(actualDACL, "(")
	_, wantedACE, _ := strings.Cut(wanted.String(), "(")
	if strings.Contains(options, "P") && actualACE != "" && actualACE == wantedACE {
		return nil
	}
	dacl, _, err := wanted.DACL()
	if err != nil {
		return err
	}
	return windows.SetSecurityInfo(handle, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}

func openLockFile(path string, create bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	disposition := uint32(windows.OPEN_EXISTING)
	if create {
		disposition = windows.OPEN_ALWAYS
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, disposition, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(handle, &info); err != nil {
		_ = windows.CloseHandle(handle)
		return nil, err
	}
	if info.FileAttributes&(windows.FILE_ATTRIBUTE_REPARSE_POINT|windows.FILE_ATTRIBUTE_DIRECTORY) != 0 {
		_ = windows.CloseHandle(handle)
		return nil, fmt.Errorf("%s is not a regular lock file", path)
	}
	return os.NewFile(uintptr(handle), path), nil
}

// Windows byte-range locks are mandatory. Lock beyond the end of any
// descriptor so a discovery process can still read it while the name is held.
func lockOffset() windows.Overlapped {
	return windows.Overlapped{OffsetHigh: 0x7fffffff, Offset: 0xfffffffe}
}

func tryLockFile(file *os.File) (bool, error) {
	offset := lockOffset()
	err := windows.LockFileEx(windows.Handle(file.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &offset)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

func unlockFile(file *os.File) error {
	offset := lockOffset()
	return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &offset)
}

func replaceRegistryFile(from, to string) error {
	const attempts = 5
	for attempt := 1; ; attempt++ {
		err := os.Rename(from, to)
		if attempt == attempts || (!errors.Is(err, windows.ERROR_ACCESS_DENIED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION)) {
			return err
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func signalOwnedGroup(process OwnedProcess, graceful bool) error {
	handle, err := openSignalTarget(process.PID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	fingerprint, _, err := processid.IdentityFromHandle(process.PID, handle)
	if err != nil {
		return err
	}
	if process.PID != process.PGID || process.Fingerprint == "" || fingerprint != process.Fingerprint {
		return &ForceDownError{Reason: fmt.Sprintf("service %q changed identity before signal", process.Service)}
	}
	if graceful {
		// Console control events may only reach groups attached to our console.
		_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(process.PID))
		return nil
	}
	return winproc.TerminateTree(process.PID, handle)
}

func signalSupervisor(metadata SessionMetadata, graceful bool) error {
	handle, err := openSignalTarget(metadata.PID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	fingerprint, started, err := processid.IdentityFromHandle(metadata.PID, handle)
	if err != nil {
		return err
	}
	if fingerprint != metadata.ProcessFingerprint || !started.Equal(metadata.ProcessStarted) {
		return &ForceDownError{Reason: "runtime process birth identity does not match metadata"}
	}
	if graceful {
		_ = windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(metadata.PID))
		return nil
	}
	if err := winproc.Terminate(handle); err != nil {
		return fmt.Errorf("terminate runtime process %d: %w", metadata.PID, err)
	}
	return nil
}

func openSignalTarget(pid int) (windows.Handle, error) {
	if pid <= 1 || uint64(pid) > math.MaxUint32 || pid == os.Getpid() {
		return 0, &ForceDownError{Reason: "invalid signal target"}
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return 0, fmt.Errorf("open process %d for recovery: %w", pid, err)
	}
	return handle, nil
}

func processGone(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, windows.ERROR_INVALID_PARAMETER)
}
