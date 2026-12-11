//go:build unix

package runtime

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

func defaultRegistryRoot() (string, error) {
	return filepath.Join(os.TempDir(), fmt.Sprintf("kranz-%d", os.Getuid())), nil
}

func registrySocketRoot(root string) (string, error) {
	if len(filepath.Join(root, "s-0000000000000000.sock")) < 104 {
		return root, nil
	}
	root = filepath.Join("/tmp", fmt.Sprintf("kz-%d", os.Getuid()))
	return root, ensureOwnedDirectory(root)
}

func ensureOwnedDirectory(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("%s is not a real directory", path)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Getuid() {
		return fmt.Errorf("%s is not owned by the current user", path)
	}
	return os.Chmod(path, 0o700)
}

func openLockFile(path string, create bool) (*os.File, error) {
	flags := os.O_RDWR | syscall.O_CLOEXEC
	if create {
		flags |= os.O_CREATE
	}
	return os.OpenFile(path, flags, 0o600)
}

func tryLockFile(file *os.File) (bool, error) {
	err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

func unlockFile(file *os.File) error {
	return syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
}

func replaceRegistryFile(from, to string) error { return os.Rename(from, to) }

func signalOwnedGroup(process OwnedProcess, graceful bool) error {
	// The caller validates ancestry. Refresh identity immediately before
	// signalling the process group.
	pgid, fingerprint, err := processIdentity(process.PID)
	if err != nil {
		return err
	}
	if pgid != process.PGID || fingerprint != process.Fingerprint {
		return &ForceDownError{Reason: fmt.Sprintf("service %q changed identity before signal", process.Service)}
	}
	return syscall.Kill(-process.PGID, recoverySignal(graceful))
}

func signalSupervisor(metadata SessionMetadata, graceful bool) error {
	if err := validateSupervisor(metadata); err != nil {
		return err
	}
	return syscall.Kill(metadata.PID, recoverySignal(graceful))
}

func recoverySignal(graceful bool) syscall.Signal {
	if graceful {
		return syscall.SIGTERM
	}
	return syscall.SIGKILL
}

func processGone(err error) bool {
	return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH)
}
